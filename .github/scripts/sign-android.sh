#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?VERSION is required}"

if [[ -z "${ANDROID_KEYSTORE_BASE64:-}" && -z "${ANDROID_KEYSTORE_PASSWORD:-}" ]]; then
  echo "::notice::No Android release key configured. Skipping Android distribution."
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

mkdir -p "$work/signed" dist
archive="dist/synlink-app-$VERSION-android.zip"
rm -f "$archive"
for abi in armeabi-v7a arm64-v8a x86_64; do
  input="apks/app-$abi-release.apk"
  test -s "$input" || { echo "::error::Missing Android APK $input"; exit 1; }
  apk="$work/signed/synlink-$VERSION-$abi.apk"
  # apksigner replaces the local test signature with the publisher's signature.
  "$signer" sign --ks "$keystore" --ks-pass env:ANDROID_KEYSTORE_PASSWORD \
    --key-pass env:ANDROID_KEYSTORE_PASSWORD --out "$apk" "$input"
  "$signer" verify "$apk"
done
unset ANDROID_KEYSTORE_PASSWORD
zip -0j "$archive" "$work"/signed/*.apk LICENSE THIRD-PARTY-NOTICES
unzip -tq "$archive"
echo 'signed=true' >> "$GITHUB_OUTPUT"
