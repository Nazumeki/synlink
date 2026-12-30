# Synlink

[English](README.md) | 简体中文

Synlink 通过 EasyConnect 或 aTrust 连接 VPN，在本机提供 SOCKS5 和 HTTP 代理，也支持手机通过 Shadowsocks 接入。Synlink 的可执行文件内置了这两种 VPN 客户端。如果登录时必须使用厂商提供的客户端，请参考 [Docker 部署指南](docs/docker.md)。

## 下载

在 [GitHub Releases](https://github.com/Nazumeki/synlink/releases) 选择桌面应用（`synlink-v*`）或命令行客户端（`synlink-cli-v*`）。安装前，请将安装文件的 SHA-256 值与同一版本的 `SHA256SUMS` 进行核对。

| 平台 | 桌面应用 | 命令行客户端 | 安装方法 |
| --- | --- | --- | --- |
| Windows | x64 | x64 和 ARM64 | 运行以 `-setup.exe` 结尾的文件。安装后从开始菜单启动应用，或打开新终端使用命令行客户端。 |
| macOS | Intel 和 Apple 芯片 | Intel 和 Apple 芯片 | 双击 `.pkg`。桌面应用安装到「应用程序」，命令行客户端安装到 `/usr/local/bin`。 |
| Debian / Ubuntu | AMD64 | AMD64 或 ARM64 | 将实际文件名代入 `sudo apt install ./文件名.deb`。桌面应用需要 Debian 13、Ubuntu 24.04 或更高版本。 |

Windows 安装程序未签名，macOS 安装程序未签名且未经公证。安装后可在应用的**设置**中查看版本号，或运行 `synlink --version` 查看命令行客户端的版本号。

**Android** 按架构分别提供已签名的 APK。直接安装与设备匹配的 APK，通常选择 `arm64-v8a`。

**iPhone 和 iPad** 需要 iOS 或 iPadOS 15 及以上版本。下载以 `-ios-unsigned.ipa` 结尾的 ARM64 真机构建，使用适用于设备的证书和描述文件签名后再安装。详见 [iOS 构建指南](gui/README.zh-CN.md#运行和打包)。

## 桌面和移动应用

Flutter 图形客户端支持 Windows、macOS、Linux、Android 和 iOS。使用方法和构建步骤见[图形客户端指南](gui/README.zh-CN.md)。

选择协议，填写网关主机名和端口，点击 **连接**。登录后，将代理地址复制到浏览器或代理客户端中。也可以在连接前通过 **分流配置** 导出配置文件。

点击 **分流配置** 和 **设置** 之间的地球图标，即可切换简体中文和英语。

通过 OAuth 或 CAS 登录后，应用会记住登录方式。网关允许时，应用还会保存可继续使用的会话。在 **设置** → **已保存的登录信息** 中可以查看或删除记录。[了解登录信息的保存方式](gui/README.zh-CN.md#已保存的登录信息)。

![Synlink 的 Windows 英文浅色界面和 Android 简体中文深色界面](docs/gui.webp)

只有配置了代理的应用才会通过 Synlink 访问网络。在移动设备上请保持 Synlink 运行，系统可能会挂起后台会话。

## 命令行

安装 Go 1.26 或更高版本。根据学校或单位的 VPN 使用指南选择协议，将 `vpn.campus.example` 替换为网关主机名，然后在仓库根目录运行对应的命令。默认端口为 443。

```sh
go run . easyconnect --server vpn.campus.example
go run . atrust --server vpn.campus.example --port 8443
```

核对终端显示的网关地址，按提示登录。使用 aTrust 时，请从网关提供的登录方式中选择一种。如果选择 CAS 或 OAuth2，请在浏览器中打开终端显示的链接，再将回调网址粘贴到终端。请勿分享会话链接或终端输出。按 Ctrl+C 断开连接。

运行 `go build .` 可生成独立的可执行文件。使用时，将上述命令中的 `go run .` 替换为 Windows 下的 `.\synlink.exe` 或 Linux 和 macOS 下的 `./synlink`。运行 `go test ./...` 可在本地执行测试，无需校园网账号。

Synlink 使用系统信任的根证书验证网关和隧道证书。如果证书不受信任或主机名不匹配，连接将失败。为兼容 EasyConnect 协议，隧道仍使用较旧的 TLS 1.1 和 RC4。如果学校或单位提供更现代的 VPN 协议，建议优先使用。

## 配置应用代理

| 代理类型 | 地址 |
| --- | --- |
| SOCKS5 | `127.0.0.1:11080` |
| HTTP（支持 CONNECT） | `127.0.0.1:18888` |

Synlink 按规则分流。匹配网关 IPv4 规则或 aTrust 域名规则的流量通过 VPN，其余流量（包括 IPv6）直连。解析域名时，Synlink 优先使用网关下发的记录和可用的 VPN DNS，再尝试系统 DNS。本机的其他用户也能访问这两个代理端口。

在 **v2rayN**、Proxifier 或浏览器中添加 SOCKS5 代理，地址填 `127.0.0.1:11080`，无需认证。如果应用支持通过代理解析域名，请开启该选项，让 Synlink 收到校内主机名。支持 HTTP 代理的应用也可以使用 `127.0.0.1:18888`。

### 自动生成分流配置

在图形客户端中，可直接通过 **分流配置** 选择配置和保存位置，无需先登录。命令行客户端连接成功后会在当前目录的 `synlink-profiles/` 下生成七份配置。使用 Docker 或需要提前生成配置时，将以下示例中的地址改为自己的 VPN 网关，运行命令即可，无需登录。

```sh
go run . profiles --server vpn.zju.edu.cn
```

在这个示例中，配置会将 `zju.edu.cn` 及其子域名交给 Synlink。VPN 网关和常用的校内登录主机（`auth`、`authserver`、`cas`、`login`、`sso`）优先直连。仅当网关域名以 `.edu.cn` 或 `.edu` 结尾时，Synlink 才会推断学校域名。

七份[分流配置模板](internal/profiles/)共用一份[学术与学习平台域名列表](internal/profiles/profiles.go)，涵盖知网、万方、ScienceDirect、PubScholar、国家智慧教育公共服务平台、学堂在线等。对于多个服务共用的域名，规则只匹配指定服务，例如百度学术的 `xueshu.baidu.com`。其余流量（包括直接访问 IP 地址的请求）直连。能否访问资源仍取决于 VPN 策略和学校的订阅权限。

更换网关后，请在客户端重新加载或导入配置。命令行客户端每次连接都会覆盖生成的文件。如需添加网段或让其他登录页面直连，请在单独的副本中修改。

### 桌面客户端分流

| 客户端 | 启动方式 | 应用代理设置 |
| --- | --- | --- |
| Mihomo / Clash Verge Rev | 导入 `synlink-profiles/mihomo.yaml`，选择规则模式并开启系统代理 | HTTP 或 SOCKS5，`127.0.0.1:17890` |
| V2Ray | `v2ray run -c synlink-profiles/v2ray.json` | SOCKS5，`127.0.0.1:17891` |
| sing-box | `sing-box run -c synlink-profiles/sing-box.json` | HTTP 或 SOCKS5，`127.0.0.1:17892` |
| Xray | `xray run -c synlink-profiles/xray.json` | SOCKS5，`127.0.0.1:17893` |
| Surge for Mac | 导入 `synlink-profiles/surge.conf` 并选择规则模式 | 开启 Surge 系统代理 |

运行 `go test -count=1 -v ./internal/proxy -run TestClientProfiles` 可验证校园网、学术网站、学习平台和直连规则。测试使用临时端口，调用 `PATH` 中的 `mihomo`、`v2ray`、`sing-box` 和 `xray`，自动跳过未安装的客户端。

### 手机客户端

在可信的局域网内，将以下示例中的 IP 换成电脑的局域网 IPv4 地址。请在电脑防火墙中设置规则，仅允许你的手机访问 TCP 和 UDP 的 18388 端口。

```sh
go run . easyconnect --server vpn.campus.example --mobile 192.168.1.20
```

`atrust` 也支持 `--mobile`。使用 **Shadowrocket**、**v2rayNG** 等 Shadowsocks 客户端扫描终端二维码，或导入 [SIP002](https://shadowsocks.org/doc/sip002.html) 格式的 `ss://` 链接。手动添加时，服务器填写电脑的局域网地址，端口填写 `18388`，加密方式选择 `aes-256-gcm`，密码填写终端显示的会话密码。请勿分享二维码和链接。每次重启 Synlink 后需重新导入。

链接只包含节点信息。请另行使用 `synlink-profiles/` 中的分流规则。

- **Shadowrocket** — 选中 Synlink 节点，将全局路由设为「配置」，然后加载 `shadowrocket.conf`。
- **Quantumult X** — 将 Shadowsocks 节点命名为 `Synlink`，把 `quantumult-x.conf` 中的规则合并到 `[filter_local]` 下，放在匹配范围更广的规则之前。只保留一条末尾规则。
- **Stash 或手机版 Mihomo** — 在 `mihomo.yaml` 的私人副本中，用下面的内容替换整个 `proxies` 段，并修改局域网地址和密码。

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

## 其他 VPN 协议

各校提供的 VPN 服务示例见 [VPN 使用指南](docs/campus-vpn.md)。如果学校或单位提供了 [WireGuard](https://wiki.metacubex.one/en/config/proxies/wg/)、[OpenVPN](https://wiki.metacubex.one/en/config/proxies/openvpn/) 或 IKEv2 配置，请直接在兼容的客户端中使用。如果 WebVPN 仅支持浏览器访问，请通过其门户网站访问资源。

在 Linux 上，如果网关兼容 Cisco AnyConnect、Pulse 或 Array，可以配合使用 [OpenConnect](https://www.infradead.org/openconnect/protocols.html) 和 [ocproxy](https://manpages.debian.org/trixie/ocproxy/ocproxy.1.en.html) 在本机提供 SOCKS5 代理。请根据网关类型将 `--protocol` 设为 `anyconnect`、`pulse` 或 `array`。

```sh
openconnect --protocol=anyconnect --script-tun --script "ocproxy -D 11080" vpn.campus.example
```

## 发布版本

图形客户端和命令行客户端共用 Git 标签指定的版本号。在要发布的提交上创建并推送新标签，例如正式版 `v0.1.0` 或预发布版 `v0.1.0-rc.2`。标签必须包含三段数字，不能附加 `+build` 构建元数据。

```sh
git tag -a v0.1.0 -m "Synlink v0.1.0"
git push origin v0.1.0
```

[CI](.github/workflows/ci.yml) 负责 Go、Flutter、分流、配置和发布文件清单的检查。提交拉取请求或推送到 `main` 时，[Release](.github/workflows/release.yml) 会与 CI 并行构建和测试安装程序。推送新版本标签后，Release 会对标签指向的提交运行 CI，验证安装程序和未签名的 IPA 后再发布安装文件、校验值和下载链接。[Android 签名](gui/README.zh-CN.md#android-发布签名)为可选配置。

如需预览安装程序，请在 GitHub 中选择 **Actions → Release → Run workflow**，然后下载对应平台的构建产物。未签名的 iOS IPA 包含在 `installers-macOS` 中。手动运行时即使选择标签，也会跳过签名和发布。分支预览版显示 `dev-<提交哈希>`，本地构建默认显示 `dev`。

## 许可证

Synlink 采用 [GNU AGPL v3](LICENSE)。第三方组件的版权声明和许可条款见 [THIRD-PARTY-NOTICES](THIRD-PARTY-NOTICES)。
