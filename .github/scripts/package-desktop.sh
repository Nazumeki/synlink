#!/usr/bin/env bash
set -euo pipefail

: "${VERSION:?VERSION is required}"
: "${RUNNER_OS:?RUNNER_OS is required}"

# Run in gui/ after flutter build. Keep the native libraries and assets together.
mkdir -p build/dist
output="build/dist/synlink-app-$VERSION"
case "$RUNNER_OS" in
  Linux)
    bundle=build/linux/x64/release/bundle
    test -x "$bundle/synlink"
    test -s "$bundle/lib/libsynlink_core.so"
    test -d "$bundle/data/flutter_assets"
    archive="$output-linux-amd64.tar.gz"
    rm -f "$archive"
    tar -czf "$archive" -C .. LICENSE THIRD-PARTY-NOTICES -C "gui/$bundle" .
    tar -tzf "$archive" >/dev/null
    ;;
  Windows)
    bundle=build/windows/x64/runner/Release
    test -s "$bundle/synlink.exe"
    test -s "$bundle/synlink_core.dll"
    test -d "$bundle/data/flutter_assets"
    # Git Bash's GNU tar cannot create ZIP archives. Use Windows' bsdtar.
    : "${SYSTEMROOT:?SYSTEMROOT is required}"
    tar_exe="$SYSTEMROOT/System32/tar.exe"
    test -f "$tar_exe" || { echo "::error::Windows tar.exe not found"; exit 1; }
    archive="$output-windows-amd64.zip"
    rm -f "$archive"
    "$tar_exe" -a -cf "$archive" -C .. LICENSE THIRD-PARTY-NOTICES -C "gui/$bundle" .
    "$tar_exe" -tf "$archive" >/dev/null
    ;;
  macOS)
    app=build/macos/Build/Products/Release/Synlink.app
    test -x "$app/Contents/MacOS/Synlink"
    rm -rf build/package
    mkdir -p build/package
    ditto "$app" build/package/Synlink.app
    cp ../LICENSE ../THIRD-PARTY-NOTICES build/package/
    archive="$output-macos.zip"
    rm -f "$archive"
    ditto -c -k --sequesterRsrc build/package "$archive"
    unzip -tq "$archive"
    ;;
  *) echo "Unsupported desktop platform $RUNNER_OS" >&2; exit 1 ;;
esac
