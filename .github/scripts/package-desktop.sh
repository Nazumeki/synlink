#!/usr/bin/env bash
set -euo pipefail

# Run in gui/ after flutter build. Keep the native libraries and assets together.
mkdir -p build/dist
output="build/dist/synlink-app-$VERSION"
case "$RUNNER_OS" in
  Linux)
    bundle=build/linux/x64/release/bundle
    test -x "$bundle/synlink"
    test -s "$bundle/lib/libsynlink_core.so"
    test -d "$bundle/data/flutter_assets"
    tar -czf "$output-linux-amd64.tar.gz" -C .. LICENSE THIRD-PARTY-NOTICES -C "gui/$bundle" .
    tar -tzf "$output-linux-amd64.tar.gz" >/dev/null
    ;;
  Windows)
    bundle=build/windows/x64/runner/Release
    test -s "$bundle/synlink.exe"
    test -s "$bundle/synlink_core.dll"
    test -d "$bundle/data/flutter_assets"
    # Git Bash's GNU tar cannot create ZIP archives. Use Windows' bsdtar.
    "$SYSTEMROOT/System32/tar.exe" -a -cf "$output-windows-amd64.zip" \
      -C .. LICENSE THIRD-PARTY-NOTICES -C "gui/$bundle" .
    unzip -tq "$output-windows-amd64.zip"
    ;;
  macOS)
    app=build/macos/Build/Products/Release/Synlink.app
    test -x "$app/Contents/MacOS/Synlink"
    mkdir build/package
    ditto "$app" build/package/Synlink.app
    cp ../LICENSE ../THIRD-PARTY-NOTICES build/package/
    ditto -c -k --sequesterRsrc build/package "$output-macos.zip"
    unzip -tq "$output-macos.zip"
    ;;
  *) echo "Unsupported desktop platform $RUNNER_OS" >&2; exit 1 ;;
esac
