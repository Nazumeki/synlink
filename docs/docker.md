# Vendor client in Docker

Use this setup when sign-in requires the vendor client. Stop any native Synlink session first because both modes use the same proxy ports.

## Setup

Use Linux containers with Docker Compose v2.24.4 or newer and `/dev/net/tun`. The [VPN images](https://github.com/docker-easyconnect/docker-easyconnect) require `NET_ADMIN`.

Copy [`.env.example`](../.env.example) to `.env` in the repository root. Set `VNC_PASSWORD` to a separate eight-character alphanumeric password for the local desktop. Keep VPN credentials out of this file.

## Start a client

**EasyConnect** defaults to 7.6.7. To select another version, set `VPN_IMAGE` in `.env` to the matching [graphical image](https://github.com/docker-easyconnect/docker-easyconnect/blob/master/doc/usage.md).

```sh
docker compose up -d
```

**aTrust** opens sign-in links in Firefox inside the container. Run this command from the repository root to build the image from [`docker/atrust/`](../docker/atrust/) and start the client.

```sh
docker compose -f compose.yaml -f compose.atrust.yaml up -d --build
```

Open the [local desktop](http://127.0.0.1:18080/vnc.html?autoconnect=1&resize=scale), enter the desktop password and sign in through the vendor client. Then [connect your apps](../README.md#connect-your-apps). The proxy ports accept connections from other local users and may forward traffic outside the VPN when disconnected.

To use the [automatic client profiles](../README.md#automatic-client-profiles), run `go run . profiles --server vpn.zju.edu.cn` on the host with your own gateway name. The command writes the profiles without opening any proxy ports. Docker publishes TCP only, so disable UDP relay in your client.

## Optional phone access

Set `LAN_IP` to the host’s private IPv4 address in `.env`. Generate a separate `SS_PASSWORD` with `openssl rand -hex 32`. Restrict TCP port 18388 to your phone in the host firewall.

Add `-f compose.mobile.yaml` before `up` in the start command. For EasyConnect, run

```sh
docker compose -f compose.yaml -f compose.mobile.yaml up -d
```

Use the [phone client instructions](../README.md#phone-clients) for manual Shadowsocks setup with `LAN_IP` and `SS_PASSWORD` from `.env`. Docker publishes TCP only for both desktop and mobile proxies. Disable UDP relay in the client profiles.

## Disconnect or switch clients

Closing the desktop tab leaves the VPN running. Sign out in the vendor client, then remove the containers and their anonymous session volumes. This keeps `.env` on disk.

```sh
docker compose down --remove-orphans --volumes
```
