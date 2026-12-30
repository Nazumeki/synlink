# Synlink for desktop and mobile

English | [简体中文](README.zh-CN.md)

The Flutter app runs on Windows, macOS, Linux, Android and iOS. It embeds the same Go engine as the [command-line client](../README.md#command-line). The app opens its local proxy ports when you start a session. You can export profiles offline.

Use the globe between **Profiles** and **Settings** to choose **English** (`en-US`) or **简体中文** (`zh-CH`). The change takes effect immediately, including during sign-in. Synlink remembers your language even when **Remember gateway** is off.

![Synlink in English on Windows in light mode and Simplified Chinese on Android in dark mode](../docs/gui.webp)

## Connect

1. Choose **EasyConnect** or **aTrust**. In **Server**, enter the gateway hostname from your campus guide without `https://`. Leave **Port** at `443` unless your guide specifies another port.
2. Choose **Connect** and follow the sign-in steps. For CAS or OAuth, use **Open browser**, then paste the callback URL into Synlink. Treat these links like passwords.
3. Once **Connected** appears, use the copy buttons to configure a browser or proxy client. Use SOCKS5 at `127.0.0.1:11080` with proxy DNS or HTTP at `127.0.0.1:18888`. Other users on the device can access these local ports.
4. Choose **Disconnect** to close the session. During sign-in, **Cancel**, Escape or the Android back button cancels the request.

Synlink only handles traffic from apps configured to use its proxies. It applies the [same split routing rules](../README.md#connect-your-apps) as the command-line client. It does not install a system VPN or a background service. Android and iOS may suspend the app in the background.

## Saved sign-ins

On a personal device you can reuse a sign-in for the same gateway, port, protocol and login domain. Synlink uses the operating system’s secure storage. It saves new credentials only after the VPN connects. If secure storage is unavailable, you can still sign in manually.

- **OAuth 2 and CAS** use your browser. **Remember this sign-in** is on by default. Synlink remembers the provider and can offer **Resume** when the gateway issues a secure, persistent VPN session. The gateway can revoke it at any time. Synlink limits reuse to the earlier of the cookie’s expiry and 24 hours. If the session expires or the gateway requires a fresh login, use the browser again. You can also select the provider directly for a new login.
- **EasyConnect and aTrust passwords** are saved only when you turn on **Save password on this device**. To update one, choose **Use a different account or password** and enable **Replace saved sign-in**. The previous entry stays in place if the new connection fails.
- **Settings** → **Saved sign-ins** lists masked accounts, providers and session expiry times. Select the trash icon to forget one entry or **Forget all sign-ins** to remove several. This only clears Synlink’s local copies. Disconnect separately and sign out in your browser to end those sessions.

On a shared device, turn off **Remember sign-ins** in **Settings** and choose **Done**. This pauses saving and reuse. Remove existing entries separately. **Remember gateway** controls only the hostname, port and protocol.

Browser passwords stay in the browser. Synlink never saves callback URLs, authorization codes, CAS tickets or verification codes. Keep copied links private and clear sensitive items from your clipboard history. Exported profiles contain no saved credentials.

## Export a profile

Open **Profiles**, check **Gateway server** and choose one of the [seven client configurations](../README.md#automatic-client-profiles). Save the file and import it into the matching proxy client. When you change gateways, export and import the profile again.

## Share with a phone

1. On a trusted LAN, restrict TCP and UDP port `18388` to your phone in this device’s firewall.
2. Before connecting, open **Settings** and turn on **Share over LAN**. Enter this device’s private IPv4 address in **Local IPv4 address** and choose **Done**.
3. Connect and expand **Share with a phone**. Scan the QR code or import the link into a [Shadowsocks client on your phone](../README.md#phone-clients). Both contain the session password. Keep them private.

Sharing ends when you disconnect. Enable it again and import the new link for the next session.

## Build from source

Use a checkout of the entire repository. Install Go 1.26 or later, Flutter 3.50.4 with Dart 3.14.4, and the toolchain for your target. Put `go` and `flutter` on your path.

### Windows

Install Visual Studio with **Desktop development with C++** and **C++ ATL** for the MSVC toolset used by CMake. From the repository root, run these commands using PowerShell 7 (`pwsh`).

```powershell
cd gui
pwsh -File .\tool\setup-windows.ps1
flutter build windows
```

Start `build\windows\x64\runner\Release\synlink.exe` on x64 Windows. Keep the DLLs and `data` directory beside it.

The [setup script](tool/setup-windows.ps1) uses your Go module and build caches, resolves the Flutter plugins, and creates directory junctions without requiring Developer Mode. It uses Zig on `PATH` or downloads and verifies Zig 0.17.1 under `%LOCALAPPDATA%\SynlinkDev`. To use an existing compiler, run `pwsh -File .\tool\setup-windows.ps1 -ZigPath 'C:\Tools\zig\zig.exe'`.

The script saves only local tool paths in the ignored `.native-tools.json`. Run it again after `flutter clean`, changing plugins, or moving the Go caches or compiler. For subsequent builds use `flutter build windows` directly.

For Android builds from Windows, set `$env:ANDROID_HOME` to the Android SDK directory in the current PowerShell session if `flutter doctor -v` cannot find it. Then run the Android release command below. The Android build uses the NDK compiler.

### Other build hosts

From the repository root, run the following commands.

```sh
cd gui
flutter doctor -v
flutter pub get --enforce-lockfile
flutter devices
```

### Run and package

Run `flutter run -d <device-id>` in `gui/`, for example `flutter run -d windows`. Use the device ID reported by Flutter for a phone, tablet, emulator or simulator.

| Target | Build requirements | Release build in `gui/` |
| --- | --- | --- |
| Windows | [Windows setup](#windows) | `flutter build windows --release` |
| Linux | Clang, CMake, Ninja, pkg-config, GTK 3, liblzma and libsecret development packages | `flutter build linux --release` |
| macOS | macOS with Xcode and its command-line tools | `flutter build macos --release` |
| Android | Android SDK, JDK 17 and the Flutter-selected Android NDK | `flutter build apk --release --split-per-abi` |
| iOS and iPadOS | macOS with Xcode and an iOS SDK | `flutter build ios --release --no-codesign` |

Keep the entire Windows `runner/Release` or Linux `release/bundle` directory together. Linux uses the desktop file chooser portal for export and requires libsecret plus a keyring service such as GNOME Keyring for saved sign-ins. On Ubuntu install `libsecret-1-dev` to build and `libsecret-1-0` to run.

Local Android builds use a debug signing key for testing.

The iOS command produces `build/ios/iphoneos/Runner.app`. The [release script](../.github/installers/ios.sh) places that device build in `Payload/Runner.app` inside the unsigned IPA. Before installing, sign the embedded frameworks and the app, and include a matching provisioning profile for the app. For a local build, open `ios/Runner.xcworkspace` in Xcode, select a signing team and run on your device.

In [release builds](../README.md#publishing-a-release), **Settings** shows the full Git tag. Flutter uses the numeric part as its build name and the workflow run number as its build number. Leave the development version in `pubspec.yaml` unchanged.

### Android release signing

To distribute Android builds, add two repository secrets under **Settings → Secrets and variables → Actions** before pushing a release tag.

- `ANDROID_KEYSTORE_BASE64` holds the Base64-encoded contents of a keystore with a single release key.
- `ANDROID_KEYSTORE_PASSWORD` holds the shared password for the keystore and its key.

Keep the same key for updates. The workflow checks the native library and license files, replaces the debug signature, then verifies and publishes each APK separately (`arm64-v8a`, `armeabi-v7a` and `x86_64`). With both secrets absent, Android still builds and the release omits the APKs. Incomplete or invalid credentials fail the release.

## Development

Edit the [English and Chinese translations](lib/l10n/) in the `.arb` files. Flutter generates the Dart localizations during `flutter pub get`. Run `flutter gen-l10n` to regenerate them after editing.

The [build hook](hook/build.dart) compiles [the Go binding](native/main.go) and registers it as a Flutter native asset. [Dart FFI](lib/native.dart) waits for sign-in prompts and connection events on a worker isolate. The app and CLI share [session control and validation](../internal/app/app.go) and [profile generation and templates](../internal/profiles/). Rebuild the app after editing Go code or templates.

```sh
# From gui/
dart format --output=none --set-exit-if-changed hook lib test
flutter analyze
flutter test
cd ..
go vet ./...
go test ./...
```

Run Flutter tests on a desktop host with its build tools installed and ports `11080` and `18888` free. The tests use local sockets and simulated sign-in prompts. No campus credentials are required.
