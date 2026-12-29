#!/usr/bin/env bash
set -euo pipefail

clients=$(mktemp -d)
trap 'rm -rf "$clients"' EXIT
pushd "$clients" >/dev/null

fetch() {
  local file=${1##*/}
  curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
    --retry 3 --max-time 90 "https://github.com/$1" -o "$file"
  echo "$2  $file" | sha256sum --check
}
fetch MetaCubeX/mihomo/releases/download/v1.19.36/mihomo-linux-amd64-compatible-v1.19.36.gz \
  fd5dffb1d8b3a9428fc63b42dc31c7620165cb46a76e0fe313eb1d41ef4d0f69
fetch v2fly/v2ray-core/releases/download/v5.53.0/v2ray-linux-64.zip \
  6bbb8aee65a57d0b12599b4b7c842b3ad0daca4436e661d94015c447cb31b4fa
fetch SagerNet/sing-box/releases/download/v1.14.11/sing-box-1.14.11-linux-amd64.tar.gz \
  4ee312005becc6cdb9315508f42238d2908eac62cde895d2000aa278ec7feeec
fetch XTLS/Xray-core/releases/download/v26.12.22/Xray-linux-64.zip \
  70d9c5eaee8950b117c1a00ee118ae1e65d3bfd4217c7447a4b37b0cb9d7d34e
gzip -dc mihomo-*.gz > mihomo
unzip -q v2ray-linux-64.zip v2ray
tar -xzf sing-box-*.tar.gz --strip-components=1 --wildcards '*/sing-box'
unzip -q Xray-linux-64.zip xray
chmod +x mihomo v2ray sing-box xray

popd >/dev/null
export PATH="$clients:$PATH"
for core in mihomo v2ray sing-box xray; do
  test "$(command -v "$core")" = "$clients/$core"
done
go test -count=1 -timeout=90s -v -run '^TestClientProfiles$' ./internal/proxy
