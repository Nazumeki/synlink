# Synlink 桌面和移动客户端

[English](README.md) | 简体中文

Synlink 图形客户端使用 Flutter 开发，支持 Windows、macOS、Linux、Android 和 iOS。它内置了与[命令行客户端](../README.zh-CN.md#命令行)相同的 Go 引擎。开始连接时，Synlink 会打开本机代理端口。无需登录即可导出分流配置。

点击 **分流配置** 和 **设置** 之间的地球图标，选择 **简体中文**（`zh-CH`）或 **English**（`en-US`）。切换语言会立即生效，登录过程中也能切换。即使关闭 **记住网关**，Synlink 仍会记住你选择的语言。

![Synlink 的 Windows 英文浅色界面和 Android 简体中文深色界面](../docs/gui.webp)

## 连接校园网

1. 根据学校的 VPN 使用指南选择 **EasyConnect** 或 **aTrust**。在 **服务器** 中填写网关主机名，省略 `https://`。如果指南没有指定其他端口，**端口** 保持默认值 `443` 即可。
2. 点击 **连接**，按提示登录。使用 CAS 或 OAuth 登录时，点击 **打开浏览器**，在浏览器中完成登录，再将跳转后的完整回调网址粘贴到 Synlink。请勿分享登录链接或回调网址。
3. 看到 **已连接** 后，点击复制按钮，将代理地址填入浏览器或代理客户端。使用 SOCKS5 时，地址填 `127.0.0.1:11080`，并开启通过代理解析域名的选项。使用 HTTP 时，地址填 `127.0.0.1:18888`。本机的其他用户也能访问这两个端口。
4. 点击 **断开连接** 结束会话。登录过程中，点击 **取消**、按 Esc 键或使用 Android 返回键即可取消登录。

只有配置了 Synlink 代理的应用才会通过它访问网络。图形客户端与命令行客户端使用相同的[分流规则](../README.zh-CN.md#配置应用代理)。Synlink 不会安装系统级 VPN 或后台服务。在 Android 和 iOS 上，系统可能会挂起后台应用并中断连接。

## 已保存的登录信息

在个人设备上，网关、端口、协议和登录域均相同时，可以使用已保存的登录信息。Synlink 只在 VPN 连接成功后将新凭据写入系统安全存储。安全存储不可用时，仍可手动登录。

- **OAuth 2 和 CAS** 通过浏览器登录。**记住本次登录** 默认开启，Synlink 会记住登录方式。如果网关签发了允许持久保存的安全会话，下次可选择继续使用。网关可以随时撤销会话。Synlink 最多允许复用 24 小时，且不会超过网关设置的有效期。会话过期或网关要求重新登录时，请再次使用浏览器。也可直接选择登录方式，重新登录。
- **EasyConnect 和 aTrust 密码** 仅在开启 **在本机保存密码** 后保存。如需更新，请选择 **使用其他账号或密码** 并开启 **更新已保存的登录信息**。连接失败时，原记录保持不变。
- 在 **设置** → **已保存的登录信息** 中可以查看脱敏的账号、登录方式和会话过期时间。点击垃圾桶图标可删除单条记录，也可选择 **删除全部登录信息**。删除操作仅清除 Synlink 的本机记录。如需结束当前会话，请断开连接并在浏览器中退出登录。

在共享设备上，建议打开 **设置**，关闭 **记住登录信息**，然后点击 **完成**。这将暂停保存和使用登录信息。已有记录需要另行删除。**记住网关** 仅控制服务器主机名、端口和协议的保存。

浏览器中的密码由浏览器管理。Synlink 不会保存回调网址、授权码、CAS 票据或验证码。请勿分享登录链接，并及时清理剪贴板历史记录中的敏感内容。导出的分流配置不包含已保存的凭据。

## 导出分流配置

打开 **分流配置**，核对 **网关服务器** 中的主机名，从[七种客户端配置](../README.zh-CN.md#自动生成分流配置)中选择所需的一项。在系统对话框中保存文件，再将文件导入对应的代理客户端。更换网关后，请重新导出并导入配置。

## 共享给手机

1. 仅在可信的局域网内开启共享。在本机防火墙中设置规则，仅允许你的手机访问 TCP 和 UDP 的 `18388` 端口。
2. 连接前打开 **设置**，开启 **局域网共享**，在 **本机 IPv4 地址** 中填写本机的局域网 IPv4 地址，然后点击 **完成**。
3. 连接成功后，展开 **共享给手机**，用[手机上的 Shadowsocks 客户端](../README.zh-CN.md#手机客户端)扫描二维码或导入链接。二维码和链接都包含本次会话的密码，请勿分享。

断开连接后，共享随即结束。下次使用时，请重新开启共享并导入新的链接。

## 从源码构建

请先克隆完整仓库。安装 Go 1.26 或更高版本、Flutter 3.50.4（含 Dart 3.14.4）以及目标平台所需的构建工具。确保能在终端中运行 `go` 和 `flutter`。

### Windows

安装 Visual Studio 并勾选「使用 C++ 的桌面开发」工作负载及与 CMake 所用 MSVC 工具集匹配的 **C++ ATL** 组件。在仓库根目录使用 PowerShell 7（`pwsh`）执行以下命令。

```powershell
cd gui
pwsh -File .\tool\setup-windows.ps1
flutter build windows
```

在 x64 Windows 上运行 `build\windows\x64\runner\Release\synlink.exe`。请将同目录下的 DLL 和 `data` 文件夹一并保留。

[准备脚本](tool/setup-windows.ps1) 会使用本机的 Go 模块缓存和编译缓存，解析 Flutter 插件并创建目录联接，无需开启开发者模式。脚本优先使用 `PATH` 中的 Zig。如果找不到已配置的编译器，脚本会下载 Zig 0.17.1 到 `%LOCALAPPDATA%\SynlinkDev` 并校验文件。也可以运行 `pwsh -File .\tool\setup-windows.ps1 -ZigPath 'C:\Tools\zig\zig.exe'` 指定已有的编译器。

脚本只将本机工具路径写入 Git 忽略的 `.native-tools.json`。执行 `flutter clean`、更换插件、移动 Go 缓存或编译器后，请重新运行准备脚本。平时直接运行 `flutter build windows` 即可。

从 Windows 构建 Android 应用时，如果 `flutter doctor -v` 找不到 Android SDK，请在当前 PowerShell 会话中将 `$env:ANDROID_HOME` 设为 SDK 安装目录，再执行下表中的 Android 构建命令。Android 构建使用 NDK 编译器。

### 在其他系统上构建

从仓库根目录执行以下命令。

```sh
cd gui
flutter doctor -v
flutter pub get --enforce-lockfile
flutter devices
```

### 运行和打包

在 `gui/` 目录下运行 `flutter run -d <设备 ID>`，例如 `flutter run -d windows`。如果使用手机、平板电脑或模拟器，请将 `<设备 ID>` 替换为 `flutter devices` 列出的对应 ID。

| 目标平台 | 构建要求 | 在 `gui/` 目录下构建发布版本 |
| --- | --- | --- |
| Windows | [Windows 构建准备](#windows) | `flutter build windows --release` |
| Linux | 安装 Clang、CMake、Ninja、pkg-config，以及 GTK 3、liblzma 和 libsecret 的开发包 | `flutter build linux --release` |
| macOS | 在 macOS 上安装 Xcode 及其命令行工具 | `flutter build macos --release` |
| Android | 安装 Android SDK、JDK 17 和 Flutter 指定版本的 Android NDK | `flutter build apk --release --split-per-abi` |
| iOS 和 iPadOS | 在 macOS 上安装 Xcode 和 iOS SDK | `flutter build ios --release --no-codesign` |

打包时，请保留 Windows 的整个 `runner/Release` 目录或 Linux 的整个 `release/bundle` 目录。Linux 通过桌面环境的文件选择器门户导出配置，保存登录信息需要 libsecret 和 GNOME Keyring 等密钥环服务。在 Ubuntu 上，构建时请安装 `libsecret-1-dev`，运行时需要 `libsecret-1-0`。

本地 Android 构建使用调试密钥签名，仅供测试。

上面的 iOS 命令会生成 `build/ios/iphoneos/Runner.app`。[发布脚本](../.github/installers/ios.sh)会将此真机构建放入未签名 IPA 的 `Payload/Runner.app` 目录。安装前，请为内嵌框架和应用签名，并为应用提供匹配的描述文件。如需从源码构建并安装，请用 Xcode 打开 `ios/Runner.xcworkspace`，选择签名团队并在设备上运行。

[发布版本](../README.zh-CN.md#发布版本)时，**设置** 中会显示完整的 Git 标签。Flutter 使用标签中的三段数字作为版本号，使用工作流运行编号作为构建号。无需修改 `pubspec.yaml` 中的开发版本号。

### Android 发布签名

如需发布 Android 应用，请在推送版本标签前，进入仓库的 **Settings → Secrets and variables → Actions** 添加两个仓库密钥。

- `ANDROID_KEYSTORE_BASE64` 保存经过 Base64 编码的密钥库文件内容。密钥库中只保留一把发布密钥。
- `ANDROID_KEYSTORE_PASSWORD` 保存密钥库和发布密钥共用的密码。

后续更新请继续使用同一把密钥。工作流会检查原生库和许可文件，替换调试签名，然后分别验证并发布 `arm64-v8a`、`armeabi-v7a` 和 `x86_64` 三个架构的 APK。两项均未配置时，工作流仍会构建 Android 应用，但不会发布 APK。配置不完整或签名失败时，发布流程会终止。

## 开发与测试

中英文界面文案位于 [lib/l10n/](lib/l10n/) 下的 `.arb` 文件中。执行 `flutter pub get` 时，Flutter 会自动生成本地化代码。修改文案后可运行 `flutter gen-l10n` 重新生成。

[构建钩子](hook/build.dart)会编译 [Go 绑定](native/main.go)，并将其注册为 Flutter 原生资源。[Dart FFI 层](lib/native.dart)在单独的 isolate 中等待登录提示和连接事件。图形客户端和命令行客户端共用[会话管理与参数校验逻辑](../internal/app/app.go)以及[分流配置生成代码和模板](../internal/profiles/)。修改 Go 代码或模板后，请重新构建应用。

```sh
# 从 gui/ 目录开始
dart format --output=none --set-exit-if-changed hook lib test
flutter analyze
flutter test
cd ..
go vet ./...
go test ./...
```

请在已安装对应构建工具的桌面系统上运行 Flutter 测试，并确保本机的 `11080` 和 `18888` 端口空闲。测试使用本地套接字和模拟登录提示，无需校园网账号。
