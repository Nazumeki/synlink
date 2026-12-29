#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?VERSION is required}"
: "${PLATFORM:?PLATFORM is required}"
: "${GOARCH:?GOARCH is required}"

case "$PLATFORM" in
  linux) GOOS=linux ;;
  macos) GOOS=darwin ;;
  windows) GOOS=windows ;;
  *) echo "Unsupported CLI platform $PLATFORM" >&2; exit 1 ;;
esac
case "$GOARCH" in
  amd64 | arm64) ;;
  *) echo "Unsupported CLI architecture $GOARCH" >&2; exit 1 ;;
esac
export CGO_ENABLED=0 GOOS GOARCH

binary="synlink$(go env GOEXE)"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p dist
output="$PWD/dist/synlink-cli-$VERSION-$PLATFORM-$GOARCH"

go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o "$work/$binary" .
cp LICENSE THIRD-PARTY-NOTICES "$work"
cd "$work"
sha256sum "$binary" > SHA256SUMS
mkdir unpacked
if [[ "$GOOS" == windows ]]; then
  rm -f "$output.zip"
  zip "$output.zip" "$binary" SHA256SUMS LICENSE THIRD-PARTY-NOTICES
  unzip -q "$output.zip" -d unpacked
else
  rm -f "$output.tar.gz"
  tar -czf "$output.tar.gz" "$binary" SHA256SUMS LICENSE THIRD-PARTY-NOTICES
  tar -xzf "$output.tar.gz" -C unpacked
  test -x "unpacked/$binary"
fi
cd unpacked
test -s LICENSE
test -s THIRD-PARTY-NOTICES
sha256sum --check SHA256SUMS
if [[ "$GOOS/$GOARCH" == linux/amd64 ]]; then
  test "$(./synlink --version)" = "synlink $VERSION"
fi
