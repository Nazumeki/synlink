#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?VERSION is required}"
: "${SIGNED_ANDROID:?Android signing result is required}"
base="https://github.com/$GITHUB_REPOSITORY/releases/download/$VERSION"
cd dist

# The download links and checksums must describe exactly the same installers.
assets=()
installer() {
  local file="$1-$VERSION-$2"
  if [[ ! -f "$file" || ! -s "$file" || -L "$file" ]]; then
    echo "::error::Missing or invalid installer $file" >&2
    exit 1
  fi
  assets+=("$file")
  printf -- '- [%s](%s/%s)\n' "$3" "$base" "$file"
}

echo '## Desktop app'
installer synlink windows-amd64-setup.exe 'Windows x64'
installer synlink macos.pkg 'macOS · Apple silicon and Intel'
installer synlink linux-amd64.deb 'Debian / Ubuntu · x64'

case "$SIGNED_ANDROID" in
  true)
    echo
    echo '## Android'
    installer synlink android-arm64-v8a.apk 'ARM64 · most phones'
    installer synlink android-armeabi-v7a.apk 'ARMv7 · 32-bit devices'
    installer synlink android-x86_64.apk 'x86_64'
    ;;
  false) ;;
  *) echo '::error::Invalid Android signing result' >&2; exit 1 ;;
esac

echo
echo '## iOS and iPadOS'
installer synlink ios-unsigned.ipa 'iPhone and iPad · ARM64 · unsigned IPA'
echo
echo 'Requires iOS or iPadOS 15 or later. Before installing, sign the app and its frameworks and include a provisioning profile for your device.'

echo
echo '## Command line'
installer synlink-cli windows-setup.exe 'Windows · x64 and ARM64'
installer synlink-cli macos.pkg 'macOS · Apple silicon and Intel'
installer synlink-cli linux-amd64.deb 'Debian / Ubuntu · x64'
installer synlink-cli linux-arm64.deb 'Debian / Ubuntu · ARM64'

# Reject extra files, including stale installers, debug APKs and archives.
shopt -s dotglob
files=(*)
if (( ${#files[@]} != ${#assets[@]} )); then
  echo '::error::Unexpected files in the release directory' >&2
  exit 1
fi
sha256sum "${assets[@]}" > SHA256SUMS
echo
echo "Check your download against [SHA256SUMS]($base/SHA256SUMS) before installing."
echo 'Windows installers are unsigned. macOS installers are unsigned and unnotarized.'
