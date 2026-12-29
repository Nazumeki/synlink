#!/usr/bin/env bash
set -euo pipefail

export CGO_ENABLED=0 GOOS="${PLATFORM/macos/darwin}"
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
  zip "$output.zip" "$binary" SHA256SUMS LICENSE THIRD-PARTY-NOTICES
  unzip -q "$output.zip" -d unpacked
else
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
