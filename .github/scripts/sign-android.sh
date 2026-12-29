#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?VERSION is required}"

if [[ -z "${ANDROID_KEYSTORE_BASE64:-}" && -z "${ANDROID_KEYSTORE_PASSWORD:-}" ]]; then
  echo "::notice::No Android release key configured. Skipping Android distribution."
  echo 'signed=false' >> "$GITHUB_OUTPUT"
  exit 0
fi
: "${ANDROID_KEYSTORE_BASE64:?Missing Android release keystore}"
: "${ANDROID_KEYSTORE_PASSWORD:?Missing Android release keystore password}"

sdk="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
if [[ -z "$sdk" || ! -d "$sdk/build-tools" ]]; then
  echo "::error::Android SDK build-tools not found"
  exit 1
fi
signer=$(find "$sdk/build-tools" -type f -name apksigner | sort -V | tail -n 1)
if [[ -z "$signer" || ! -x "$signer" ]]; then
  echo "::error::Android SDK apksigner not found"
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
keystore="$work/release.keystore"
printf '%s' "$ANDROID_KEYSTORE_BASE64" | tr -d '[:space:]' | base64 --decode > "$keystore"
unset ANDROID_KEYSTORE_BASE64
test -s "$keystore" || { echo "::error::Decoded Android keystore is empty"; exit 1; }

mkdir -p dist
for abi in armeabi-v7a arm64-v8a x86_64; do
  input="apks/app-$abi-release.apk"
  test -s "$input" || { echo "::error::Missing Android APK $input"; exit 1; }
  apk="dist/synlink-app-$VERSION-android-$abi.apk"
  unzip -tq "$input" "lib/$abi/libsynlink_core.so"
  for file in LICENSE THIRD-PARTY-NOTICES; do
    unzip -p "$input" "assets/flutter_assets/assets/$file" | cmp "$file" -
  done
  # apksigner replaces the local test signature with the publisher's signature.
  "$signer" sign --ks "$keystore" --ks-pass env:ANDROID_KEYSTORE_PASSWORD \
    --key-pass env:ANDROID_KEYSTORE_PASSWORD --v4-signing-enabled false --out "$apk" "$input"
  "$signer" verify "$apk"
done
unset ANDROID_KEYSTORE_PASSWORD
echo 'signed=true' >> "$GITHUB_OUTPUT"
