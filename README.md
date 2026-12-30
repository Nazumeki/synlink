# Synlink

English | [简体中文](README.zh-CN.md)

Synlink turns an EasyConnect or aTrust VPN connection into local SOCKS5 and HTTP proxies. You can also connect a phone over Shadowsocks. The Go executable includes both VPN clients. Use the [Docker setup](docs/docker.md) if sign-in requires the vendor client.

## Downloads

On [GitHub Releases](https://github.com/Nazumeki/synlink/releases), choose **Desktop app** (`synlink-v*`) or **Command line** (`synlink-cli-v*`). Check the installer’s SHA-256 hash against `SHA256SUMS` from the same release.

| Platform | Desktop app | Command line | Installation |
| --- | --- | --- | --- |
| Windows | x64 | x64 and ARM64 | Run the file ending in `-setup.exe`. Launch Synlink from Start or open a new terminal for the CLI. |
| macOS | Intel and Apple silicon | Intel and Apple silicon | Open the `.pkg` in Installer. The app goes in Applications and the CLI in `/usr/local/bin`. |
| Debian / Ubuntu | AMD64 | AMD64 or ARM64 | Run `sudo apt install ./filename.deb` using the downloaded filename. The desktop app requires Debian 13, Ubuntu 24.04 or newer. |

Windows installers are unsigned. macOS installers are unsigned and unnotarized. To check the installed version, open **Settings** in the app or run `synlink --version`.

**Android** releases provide separate signed APKs. Install the one for your device, usually `arm64-v8a`.

**iPhone and iPad** running iOS or iPadOS 15 or later can use the ARM64 build. Download the file ending in `-ios-unsigned.ipa` and sign it with a certificate and provisioning profile for your device before installing. See the [iOS build guide](gui/README.md#run-and-package).

## Desktop and mobile app

The Flutter app runs on Windows, macOS, Linux, Android and iOS. See the [app guide](gui/README.md) for setup and build instructions.

Select the protocol, enter your gateway hostname and port, then choose **Connect**. After signing in, copy a proxy address into your browser or proxy client. You can also export a routing file from **Profiles** before connecting.

Use the globe between **Profiles** and **Settings** to switch between English and Simplified Chinese.

After an OAuth or CAS login, the app remembers the provider and saves a reusable session when the gateway permits it. Open **Settings** → **Saved sign-ins** to review or remove entries. [Learn how sign-ins are stored](gui/README.md#saved-sign-ins).

![Synlink in English on Windows in light mode and Simplified Chinese on Android in dark mode](docs/gui.webp)

Synlink provides local proxies to apps you configure. On mobile, keep Synlink running. The operating system can suspend background sessions.

## Command line

Install Go 1.26 or newer. Choose the protocol listed in your VPN guide and replace `vpn.campus.example` with the gateway hostname. Run the command from the repository root. The default port is 443.

```sh
go run . easyconnect --server vpn.campus.example
go run . atrust --server vpn.campus.example --port 8443
```

Check the displayed gateway and follow the prompts. For aTrust, select a sign-in method offered by your gateway. For CAS or OAuth2, open the displayed link in your browser and paste the callback URL into the terminal. Keep session links and terminal output private. Press Ctrl+C to disconnect.

To build a standalone executable, run `go build .`. In the commands above, replace `go run .` with `.\synlink.exe` on Windows or `./synlink` on Linux and macOS. Run `go test ./...` to test locally without a campus account.

Synlink checks gateway and tunnel certificates against the system trust store. Gateways with untrusted certificates or mismatched hostnames will fail to connect. EasyConnect uses a legacy TLS 1.1 and RC4 tunnel for protocol compatibility. Prefer a modern VPN protocol when your institution offers one.

## Connect your apps

| Proxy | Address |
| --- | --- |
| SOCKS5 | `127.0.0.1:11080` |
| HTTP with CONNECT | `127.0.0.1:18888` |

Synlink uses split routing. The gateway's IPv4 rules and aTrust domain rules select VPN traffic. Other destinations, including IPv6, connect directly. DNS lookups use gateway records and VPN DNS when available, then the system resolver. Both local proxy ports are accessible to other users on this computer.

For **v2rayN**, Proxifier or a browser, add a SOCKS5 server at `127.0.0.1:11080` with no authentication. Enable proxy DNS where available so Synlink receives campus hostnames. Apps that support HTTP proxies can use `127.0.0.1:18888`.

### Automatic client profiles

In the app, **Profiles** saves a file to a location you choose, even before sign-in. The command-line client writes seven profiles to `./synlink-profiles/` after connecting. To generate them offline or for Docker, run this command with your gateway hostname.

```sh
go run . profiles --server vpn.zju.edu.cn
```

For this example, the profiles send `zju.edu.cn` and its subdomains to Synlink. The gateway and common campus sign-in hosts (`auth`, `authserver`, `cas`, `login`, `sso`) go direct first. Synlink infers the campus only for `.edu.cn` and `.edu` gateways.

All seven [profile templates](internal/profiles/) use the same [list of academic and course domains](internal/profiles/profiles.go), including CNKI, Wanfang, ScienceDirect, PubScholar, Smart Education of China and XuetangX. On shared domains, rules target individual services such as `xueshu.baidu.com`. Other destinations, including literal IPs, go direct. Access still depends on your VPN policy and institution's subscriptions.

Reload or reimport the profile when changing gateways. The command-line client replaces generated files on each connection. Keep custom routes and any additional direct sign-in exceptions in a separate copy.

### Desktop profiles

| Client | How to start | Proxy for your apps |
| --- | --- | --- |
| Mihomo / Clash Verge Rev | Import `synlink-profiles/mihomo.yaml`, choose Rule mode and enable the system proxy | HTTP or SOCKS5 on `127.0.0.1:17890` |
| V2Ray | `v2ray run -c synlink-profiles/v2ray.json` | SOCKS5 on `127.0.0.1:17891` |
| sing-box | `sing-box run -c synlink-profiles/sing-box.json` | HTTP or SOCKS5 on `127.0.0.1:17892` |
| Xray | `xray run -c synlink-profiles/xray.json` | SOCKS5 on `127.0.0.1:17893` |
| Surge for Mac | Import `synlink-profiles/surge.conf` and choose Rule mode | Enable Surge's system proxy |

Run `go test -count=1 -v ./internal/proxy -run TestClientProfiles` to check campus, academic, course and direct routing with the four client cores on your `PATH`. The test skips missing clients and uses temporary ports.

### Phone clients

On a trusted LAN, replace the example IP with your computer’s private IPv4 address. Restrict TCP and UDP port 18388 to your phone in the host firewall.

```sh
go run . easyconnect --server vpn.campus.example --mobile 192.168.1.20
```

The same flag works with `atrust`. In **Shadowrocket**, **v2rayNG** or another Shadowsocks client, scan the terminal QR code or import the [SIP002](https://shadowsocks.org/doc/sip002.html) `ss://` link. For manual setup, use the computer’s LAN address, port `18388`, cipher `aes-256-gcm` and the printed session password. Keep the QR code and link private. Import again after each restart.

The link adds a server. Use the rules from `synlink-profiles/` separately.

- **Shadowrocket** — select Synlink and load `shadowrocket.conf` in configuration mode.
- **Quantumult X** — name your Shadowsocks server `Synlink` and merge the rules from `quantumult-x.conf` into `[filter_local]` before broader rules. Keep a single final rule.
- **Stash or Mihomo on a phone** — in a private copy of `mihomo.yaml`, replace the entire `proxies` section as shown below. Update the LAN address and password.

```yaml
proxies:
  - name: Synlink
    type: ss
    server: 192.168.1.20
    port: 18388
    cipher: aes-256-gcm
    password: "REPLACE_WITH_SESSION_PASSWORD"
    udp: true
```

## Other VPN protocols

Check the [VPN guides](docs/campus-vpn.md) for examples of the services institutions offer. Use an issued [WireGuard](https://wiki.metacubex.one/en/config/proxies/wg/), [OpenVPN](https://wiki.metacubex.one/en/config/proxies/openvpn/) or IKEv2 profile directly in a compatible client. Browser-only WebVPN portals provide access through the portal itself.

For compatible Cisco AnyConnect, Pulse or Array gateways on Linux, [OpenConnect](https://www.infradead.org/openconnect/protocols.html) and [ocproxy](https://manpages.debian.org/trixie/ocproxy/ocproxy.1.en.html) can expose a local SOCKS5 proxy. Set `--protocol` to `anyconnect`, `pulse` or `array` as appropriate.

```sh
openconnect --protocol=anyconnect --script-tun --script "ocproxy -D 11080" vpn.campus.example
```

## Publishing a release

The Git tag sets the version for both clients. From the commit to release, push a new tag such as `v0.1.0`. Use a suffix such as `-rc.2` for a prerelease. Tags require all three numeric components and cannot include `+build` metadata.

```sh
git tag -a v0.1.0 -m "Synlink v0.1.0"
git push origin v0.1.0
```

[CI](.github/workflows/ci.yml) checks Go, Flutter, routing, configuration and the release file list. On pull requests and `main`, [Release](.github/workflows/release.yml) builds and tests the installers alongside CI. For a new version tag, Release runs CI on the tagged commit and verifies the installers and unsigned IPA before publishing them with checksums and download links. [Android signing](gui/README.md#android-release-signing) is optional.

For previews, use **Actions → Release → Run workflow** and download the artifact for your OS. The `installers-macOS` artifact includes the unsigned iOS IPA. A manual run skips signing and publishing, even when you select a tag. Branch previews show `dev-<commit>`. Local builds default to `dev`.

## License

Synlink is licensed under the [GNU AGPL v3](LICENSE). See [THIRD-PARTY-NOTICES](THIRD-PARTY-NOTICES) for third-party credits and license terms.
