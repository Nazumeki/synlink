#!/usr/bin/env bash
set -euo pipefail

work=$1
ipa="dist/synlink-app-$VERSION-ios-unsigned.ipa"

# Flutter skips IPA export with --no-codesign. Use the physical-device build.
staged="$work/Payload/Runner.app"
ditto gui/build/ios/iphoneos/Runner.app "$staged"
cp LICENSE THIRD-PARTY-NOTICES "$staged/"
# Flutter adds ad hoc signatures. codesign can leave the resource directory behind.
for framework in "$staged"/Frameworks/*.framework; do
  if codesign -d "$framework" 2>/dev/null; then
    codesign --remove-signature "$framework"
  fi
  rm -rf "$framework/_CodeSignature"
done
ditto -c -k --norsrc --keepParent "$work/Payload" "$ipa"

# Check the delivered bundle, including executable permissions and native code.
ditto -x -k "$ipa" "$work/ios-check"
app="$work/ios-check/Payload/Runner.app"
plist="$app/Info.plist"
test "$(plutil -extract CFBundleIdentifier raw -o - "$plist")" = io.github.nazumeki.synlink
test "$(plutil -extract CFBundleSupportedPlatforms.0 raw -o - "$plist")" = iPhoneOS
test "$(plutil -extract CFBundleShortVersionString raw -o - "$plist")" = "$BUILD_NAME"
test "$(plutil -extract CFBundleVersion raw -o - "$plist")" = "$GITHUB_RUN_NUMBER"
test -x "$app/Runner"
for bundle in "$app" "$app"/Frameworks/*.framework; do
  if [[ -e "$bundle/embedded.mobileprovision" || -d "$bundle/_CodeSignature" ]] || codesign -d "$bundle" 2>/dev/null; then
    echo "::error::Expected an unsigned bundle without a provisioning profile at $bundle" >&2
    exit 1
  fi
done
lipo "$app/Runner" -verify_arch arm64
for framework in App Flutter synlink_core; do
  lipo "$app/Frameworks/$framework.framework/$framework" -verify_arch arm64
done
test -s "$app/Frameworks/App.framework/flutter_assets/AssetManifest.bin"
cmp LICENSE "$app/LICENSE"
cmp THIRD-PARTY-NOTICES "$app/THIRD-PARTY-NOTICES"
