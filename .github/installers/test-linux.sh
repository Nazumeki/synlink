#!/usr/bin/env bash
set -euo pipefail

# Run in a clean container so build dependencies cannot mask missing libraries.
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y --no-install-recommends /installers/*-amd64.deb \
  desktop-file-utils dbus-x11 xvfb xauth x11-utils > /dev/null
test "$(synlink --version)" = "synlink $VERSION"
desktop-file-validate /usr/share/applications/io.github.nazumeki.synlink.desktop
test -s /usr/share/doc/synlink-app/copyright
test -s /usr/share/doc/synlink-cli/copyright

# Synlink shows its window only after Flutter has rendered the first frame.
xvfb-run -a dbus-run-session -- bash -euc '
  /usr/lib/synlink/synlink &
  pid=$!
  for i in {1..20}; do
    kill -0 "$pid"
    if xwininfo -name Synlink 2>/dev/null | grep -q "Map State: IsViewable"; then
      kill "$pid"
      exit 0
    fi
    sleep 1
  done
  echo "Synlink did not display a window" >&2
  exit 1
'
