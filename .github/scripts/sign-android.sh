#!/usr/bin/env bash
set -euo pipefail

if [[ -z "${ANDROID_KEYSTORE_BASE64:-}" && -z "${ANDROID_KEYSTORE_PASSWORD:-}" ]]; then
  echo "::notice::No Android release key configured. Skipping Android distribution."
  exit 0
fi
: "${ANDROID_KEYSTORE_BASE64:?Missing Android release keystore}"
: "${ANDROID_KEYSTORE_PASSWORD:?Missing Android release keystore password}"

keystore=$(mktemp)
trap 'rm -f "$keystore"' EXIT
printf '%s' "$ANDROID_KEYSTORE_BASE64" | base64 --decode > "$keystore"
unset ANDROID_KEYSTORE_BASE64
signer=$(find "$ANDROID_HOME/build-tools" -name apksigner | sort -V | tail -1)
test -x "$signer" || { echo "::error::Android SDK apksigner not found"; exit 1; }
mkdir signed dist
for abi in armeabi-v7a arm64-v8a x86_64; do
  apk="signed/synlink-$VERSION-$abi.apk"
  # apksigner replaces the local test signature with the publisher's signature.
  "$signer" sign --ks "$keystore" --ks-pass env:ANDROID_KEYSTORE_PASSWORD \
    --key-pass env:ANDROID_KEYSTORE_PASSWORD --out "$apk" \
    "apks/app-$abi-release.apk"
  "$signer" verify "$apk"
done
unset ANDROID_KEYSTORE_PASSWORD
archive="dist/synlink-app-$VERSION-android.zip"
zip -0j "$archive" signed/*.apk LICENSE THIRD-PARTY-NOTICES
unzip -tq "$archive"
echo 'signed=true' >> "$GITHUB_OUTPUT"
