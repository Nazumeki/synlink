#!/usr/bin/env bash
set -euo pipefail

work=$1
# Debian sorts a tilde before the final version, so APT can upgrade an RC.
deb_version=${VERSION#v}
if [[ "$deb_version" == dev-* ]]; then deb_version="$BUILD_NAME-$deb_version"; fi
deb_version=${deb_version/-/\~}

build_deb() {
  local name=$1 arch=$2 root=$3
  local installer="dist/${name%-app}-$VERSION-linux-$arch.deb"
  mkdir -p "$root/DEBIAN" "$root/usr/share/doc/$name"
  # Minimal Debian systems retain copyright even when other docs are excluded.
  cat LICENSE THIRD-PARTY-NOTICES > "$root/usr/share/doc/$name/copyright"
  cat > "$root/DEBIAN/control" <<EOF
Package: $name
Version: $deb_version
Architecture: $arch
Maintainer: Synlink contributors <299201241+Nazumeki@users.noreply.github.com>
Homepage: https://github.com/Nazumeki/synlink
Section: net
Priority: optional
Description: Synlink campus VPN proxy (${name#synlink-})
EOF
  if [[ "$name" == synlink-app ]]; then
    # GTK loads the graphics libraries at runtime, outside the ELF dependency list.
    echo 'Depends: libc6 (>= 2.38), libgtk-3-0t64, libsecret-1-0, libstdc++6, libegl1, libgl1, libgles2' >> "$root/DEBIAN/control"
  fi
  dpkg-deb --root-owner-group --build "$root" "$installer"
  dpkg-deb --extract "$installer" "$root-check"
  diff -r "$root/usr" "$root-check/usr"
}

app="$work/app"
mkdir -p "$app/usr/lib/synlink"
cp -a gui/build/linux/x64/release/bundle/. "$app/usr/lib/synlink/"
test -x "$app/usr/lib/synlink/synlink"
test -s "$app/usr/lib/synlink/lib/libsynlink_core.so"
test -s "$app/usr/lib/synlink/lib/libapp.so"
test -d "$app/usr/lib/synlink/data/flutter_assets"
id=io.github.nazumeki.synlink
install -Dm644 .github/installers/synlink.desktop "$app/usr/share/applications/$id.desktop"
install -Dm644 gui/assets/synlink.png "$app/usr/share/icons/hicolor/256x256/apps/$id.png"
build_deb synlink-app amd64 "$app"
test -x "$app-check/usr/lib/synlink/synlink"

for arch in amd64 arm64; do
  root="$work/cli-$arch"
  install -Dm755 "$work/$arch/synlink" "$root/usr/bin/synlink"
  build_deb synlink-cli "$arch" "$root"
done
test "$("$work/cli-amd64-check/usr/bin/synlink" --version)" = "synlink $VERSION"
