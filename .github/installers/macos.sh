#!/usr/bin/env bash
set -euo pipefail

work=$1
mkdir -p "$work/app/Applications" "$work/cli/usr/local/bin"
ditto gui/build/macos/Build/Products/Release/Synlink.app "$work/app/Applications/Synlink.app"
lipo -create "$work/amd64/synlink" "$work/arm64/synlink" -output "$work/cli/usr/local/bin/synlink"

for client in app cli; do
  root="$work/$client"
  docs="$root/usr/local/share/doc/synlink-$client"
  mkdir -p "$docs"
  cp LICENSE THIRD-PARTY-NOTICES "$docs/"
  installer="dist/synlink-$client-$VERSION-macos.pkg"
  pkgbuild --root "$root" --install-location / \
    --identifier "io.github.nazumeki.synlink.$client" --version "$BUILD_NAME.$GITHUB_RUN_NUMBER" \
    "$installer"
  pkgutil --expand-full "$installer" "$root-check"
  cmp LICENSE "$root-check/Payload/usr/local/share/doc/synlink-$client/LICENSE"
  cmp THIRD-PARTY-NOTICES "$root-check/Payload/usr/local/share/doc/synlink-$client/THIRD-PARTY-NOTICES"
done

app="$work/app-check/Payload/Applications/Synlink.app/Contents"
cli="$work/cli-check/Payload/usr/local/bin/synlink"
test -x "$app/MacOS/Synlink"
for binary in "$app/MacOS/Synlink" "$app/Frameworks/synlink_core.framework/synlink_core" "$cli"; do
  lipo "$binary" -verify_arch x86_64 arm64
done
test "$("$cli" --version)" = "synlink $VERSION"
