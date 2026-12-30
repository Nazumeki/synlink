#!/usr/bin/env bash
set -euo pipefail

prepare="$PWD/.github/scripts/prepare-release.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
export GITHUB_REPOSITORY=Nazumeki/synlink VERSION=v0.1.0-rc.2 SIGNED_ANDROID=false
mkdir dist
for file in synlink-app-"$VERSION"-{windows-amd64-setup.exe,linux-amd64.deb,macos.pkg} \
            synlink-cli-"$VERSION"-{windows-setup.exe,linux-amd64.deb,linux-arm64.deb,macos.pkg}; do
  echo "$file" > "dist/$file"
done

verify() {
  bash "$prepare" > notes.md
  (cd dist && sha256sum --check SHA256SUMS)
  test "$(wc -l < dist/SHA256SUMS)" -eq "$1"
  for file in dist/synlink-*; do
    grep -Fq "/download/$VERSION/${file#dist/})" notes.md
  done
  rm dist/SHA256SUMS
}

reject() {
  if bash "$prepare" > /dev/null 2>&1; then
    echo "Accepted invalid release: $1" >&2
    exit 1
  fi
}

reject 'missing iOS build'
ipa="dist/synlink-app-$VERSION-ios-unsigned.ipa"
: > "$ipa"
reject 'empty iOS build'
echo ios > "$ipa"
verify 8
grep -Fq 'unsigned IPA' notes.md
if grep -q 'Android' notes.md; then exit 1; fi
echo obsolete > dist/archive.zip
reject 'extra archive'
rm dist/archive.zip
export SIGNED_ANDROID=true
reject 'missing APKs'
for abi in arm64-v8a armeabi-v7a x86_64; do
  echo "$abi" > "dist/synlink-app-$VERSION-android-$abi.apk"
done
verify 11
: > "dist/synlink-cli-$VERSION-macos.pkg"
reject 'empty installer'
