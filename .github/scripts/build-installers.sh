#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?VERSION is required}"
: "${BUILD_NAME:?BUILD_NAME is required}"
: "${GITHUB_RUN_NUMBER:?GITHUB_RUN_NUMBER is required}"

# Each Flutter runner already has Go and the native installer tools for its OS.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p dist
binary="synlink$(go env GOEXE)"
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOARCH="$arch" go build -trimpath -ldflags="-s -w -X main.version=$VERSION" \
    -o "$work/$arch/$binary" .
done
test "$("$work/$(go env GOHOSTARCH)/$binary" --version)" = "synlink $VERSION"

case "$(go env GOHOSTOS)" in
  linux) bash .github/installers/linux.sh "$work" ;;
  darwin)
    bash .github/installers/macos.sh "$work"
    bash .github/installers/ios.sh "$work"
    ;;
  windows) pwsh -NoProfile -File .github/installers/windows.ps1 "$work" ;;
  *) echo 'Unsupported installer platform' >&2; exit 1 ;;
esac
