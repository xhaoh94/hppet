# hppdesk

EasyTier 组网客户端，使用 Go + [mygo](https://github.com/egoist/mygo) 编写，支持 Windows、Linux 与 Android。

仓库：https://github.com/xhaoh94/hppet

下载：[GitHub Releases](https://github.com/xhaoh94/hppet/releases)

## 功能

- 多套 EasyTier 网络配置，支持导入 / 导出
- Windows x64 可共享和查看桌面，Android 可查看和控制 Windows 电脑。支持选择组网设备和手动输入局域网 IPv4
- 在「配置 → 节点」弹窗查看社区公共节点状态，复制地址或将节点加入当前配置
- 节点列表支持 NAT 类型中文显示，统一统计已组网节点数
- 节点卡片、配置卡片与配置弹窗内的初始节点支持拖拽调整顺序
- 连接状态、虚拟 IP、节点列表、运行日志；启动自动连接后会立即刷新一次状态
- 开机自启、静默启动、启动后自动连接（Windows / Linux）
- Android 8.0+（API 26），VpnService 组网，内核按需在线下载（稳定版 / 预览版）；自动把网络中其它节点广播的子网代理网段加入 VpnService 路由
- Android 启动时最多等待 30 秒获取 DHCP 地址，使用固定地址时跳过等待。支持事件的内核会在运行期间更新代理网段和虚拟 IP，地址冲突恢复后重新绑定 TUN。旧内核只应用启动时的路由快照。
- 客户端按事件刷新节点，并在运行期间每 15 秒核对一次中转路由。安卓应用进入后台时暂停定时核对。
- 深色 / 浅色 / 跟随系统主题

## 远程桌面（Windows x64、Android 和 Linux Dev）

[Linux x64 Dev](remote/linux/README.md) 和 Windows 均可控制其他设备，也可接受连接。Linux 控制端需要 FFmpeg，被控端需要支持 wlr-screencopy 的 Wayland 桌面。普通 Linux 发布包暂未内置该组件。

两端都需安装含远程组件的 hppdesk。在被控电脑打开「远程 → 本机」，点击「设置密码」，输入一次后保存。密码至少 6 个字符，可使用字母、数字或符号。保存密码不会自动开放访问。按需启用「允许键鼠控制」，再选择一种访问方式。

| 连接方式 | 被控端 | 查看端 |
| --- | --- | --- |
| EasyTier 组网 | 连接已启用加密和虚拟网卡的网络，打开「组网远程」开关 | 在「远程 → 组网」中点击「连接」，也可从组网页的节点卡片打开 |
| 局域网直连 | 选择 Wi-Fi 或以太网对应的本机地址，打开「局域网访问」开关 | 在「远程 → IP 连接」输入被控端显示的 IPv4，点击「直接连接」。两端须在同一私有子网，无需加入组网 |

远程页顶部可手动输入组网内设备或同一局域网设备的 IPv4 地址。若地址同时匹配两种网络，手动输入优先选择组网。打开远程页时，有访问记录就先显示「最近」，没有记录则显示「组网」。在「最近」中点击「连接」会使用上次的访问方式。组网记录只在原配置中匹配设备名和地址。

查看端输入被控端设置的密码，验证成功后自动连接，无需被控端现场确认。取消「允许键鼠控制」后仅能观看。远程访问密码需在重连时重新输入。请使用专用的高强度密码，仅交给可信人员。

无人值守默认关闭。开启后在 hppet 运行期间生效，再次启动 hppet 时会在原组网配置或原局域网网卡及地址可用后恢复监听。每次只允许一场会话，主动连接其他设备会暂停本机监听。共享时点击「正在共享屏幕」悬浮按钮可返回远程页，点击右侧红色方块可立即断开。在「远程 → 本机」可查看访问地址和权限。要停用自动恢复或修改密码，请先在「远程 → 本机」关闭对应开关。

若组网时已连通 TCP 17444 但安全握手失败，请检查双方的设备列表和内核代理设置。QUIC 或 KCP 代理可能将来源地址改成本机地址。此时可在被控端编辑当前配置，在「连接代理」中勾选「禁用 QUIC 输入」或「禁用 KCP 输入」，重新组网后刷新设备。

「最近」和「组网」中每台设备占一行，卡片上直接显示地址、系统、连接状态、访问时间和画质。点击卡片主体或连接按钮即可连接，右侧菜单可复制 IP 或管理已保存的系统密码。进入远程页、点击「刷新设备」或组网成员及地址变化时会检测远程服务。后台同步延迟和流量时，设备位置和已打开的画质面板保持不变。

首次连接使用页面顶部的「默认画质」。连接后，在会话工具栏中调整分辨率上限（720p、1080p（默认）、2K（2560×1440）或 4K（3840×2160））、码率上限（1–50 Mbps）、帧率（24、30、60 或 120 FPS，默认 30）和视频编码（H.264、H.265 或 AV1）。调整会按设备自动保存，编码在下次连接生效，其余三项会在本次会话中生效。画面按被控端屏幕的像素比例缩小到所选上限内，保留原本更低的分辨率，不改变系统显示设置。当前不会根据网速自动切换分辨率。实际帧率还受屏幕刷新率、画面变化、编解码性能和网络状况影响。

控制窗口右上角显示直连或中继、往返延迟、实际帧率、码率、丢包、分辨率和编解码信息。点击连接类型可收起或展开统计。

在被控端的「远程 → 本机」按需开启以下选项。默认均关闭。

- **允许复制文字和文件** 需要键鼠控制权限。Windows 和 Linux 控制端在画面内使用 Ctrl+C 从远端复制，Ctrl+V 把本机剪贴板传到远端并粘贴。也可通过顶部「剪贴板」手动发送或获取。每次最多 128 KiB 文字或 32 个普通文件，文件合计不超过 256 MiB。目录、符号链接和网络路径不支持。接收文件临时保存在用户缓存目录，超过一天后在下次收件时清理。
- **共享时开启隐私屏** 适用于 Windows 10 2004 及更高版本。共享时本机显示黑色遮罩，断开后自动移除，按 Ctrl+Alt+Shift+F11 可在本机紧急断开。遮罩不会禁用本地输入。
- **断开后锁定本机** 在画面共享结束时请求系统锁屏。Linux 需要支持 logind 的锁屏程序。
- **允许用系统密码解锁本机** 适用于支持远程 PAM 验证和 logind 解锁的 Linux 被控端，以及已安装 Credential Provider 的 Windows 被控端（安装版会自动注册）。Windows 和 Linux 控制端先验证远程访问密码，再验证对方当前桌面的系统密码。首次解锁可选择在控制端保存，之后可点击「一键解锁系统」。点设备菜单的「忘记系统密码」可删除。系统密码与远程访问密码分开，请为两者设置不同的密码。

默认使用 H.264。选择 H.265 或 AV1 时，电脑需能从 `PATH` 启动 FFmpeg。被控端分别需要 `libx265` 或 `libaom-av1`，桌面查看端分别需要 `hevc` 或 `libdav1d`。这些编解码器使用 CPU，帧率偏低时可调低分辨率或改用 H.264。安卓使用系统解码器，支持的编码取决于设备；连接时若本机不支持所选编码或电脑缺少对应编码器，会自动改用可用的编码并按设备保存结果。

仅共享主显示器的 SDR 画面。Windows 被控端在已登录、已解锁的桌面共享；锁屏或切换到安全桌面会中断当前共享，可在控制端通过已保存的系统密码解锁 Windows 后重新连接。不支持声音或操作管理员窗口。连接失败时请检查对方是否启用了对应访问方式，以及防火墙是否允许受信网络中的 hppet-remote.exe 使用 TCP 17444 和动态 UDP 端口。无需公网端口映射。

### 用安卓手机测试

1. 电脑保持登录、解锁并开启远程访问。安卓 8.0 及以上的 ARM64 手机安装 arm64 版，x86_64 模拟器安装 amd64 版。
2. **局域网直连**可以跳过 VPN 组件。手机和电脑在同一私有子网，打开手机「远程」，输入电脑开启局域网访问时显示的 IP，点「直接连接」并输入固定访问密码。
3. **EasyTier 组网**需要手机「设置」中的 VPN 服务组件 0.1.14 或更高版本。升级旧组件后重新连接，再到「远程 → 组网」点选电脑。旧组件会让主应用的流量绕过组网。
4. 电脑允许控制时，在「鼠标」设置中可选择两种操作方式：「鼠标指针」模式下在画面上滑动会移动鼠标指针，点击或虚拟左右键在当前指针位置点击；「屏幕触摸」模式下点击会直接在触摸位置触发左键，长按右击，单指拖动为按住左键拖动。双指滚动。「键盘」可发送文字和常用按键。被控端允许剪贴板时可在键盘栏双向复制文字。点「画质」可独立调整分辨率、码率和帧率，也可选择下次连接的视频编码，点右上角连接类型切换统计显示。全屏后点「菜单」恢复工具栏。离开应用将结束会话。

远程接收进程采用 AGPL-3.0，主程序保留 MIT 许可。手机「远程」页可导出接收组件源码。详见 [安卓构建和许可说明](remote/android/README.md)。

## 与代理软件共用组网（Android）

同一用户只能有一个系统 VPN。其他应用已在使用 VPN 时，hppet 会拦截手动连接和启动自动连接，不会主动接管。要在代理运行期间访问组网设备，代理软件需支持 `main(config)` 形式的 JavaScript 扩展脚本和兼容 Mihomo 的 `type: easytier` 出站。

1. 打开 hppet「配置」中的已有配置，选择「导出脚本」。检查虚拟网段；DHCP 配置可以在组网运行时读取实际地址，也可以手动填写。远端子网按需填写，不要把本机发布的局域网或默认路由填进去。
2. 在代理软件中导入或粘贴脚本，关联当前配置或订阅并应用，使用规则模式。已有其他脚本时需自行合并。**脚本包含网络密钥，请勿上传或公开分享。**
3. 若目标位于 `10.0.0.0/8`、`172.16.0.0/12` 或 `192.168.0.0/16`，请检查 VPN 的私有地址绕过和排除路由。优先为目标网段添加例外；不支持例外时，关闭「绕过私有路由地址」并按提示重启 VPN。关闭后其他局域网流量也会由代理规则处理，请检查相应的直连规则。
4. 手机首次发起匹配的访问时，Mihomo 才会按需启动 EasyTier 出站。请访问另一节点虚拟 IP 上已开启的 TCP 服务（如网页或远程桌面），不要只测 Ping。此时不是 hppet 内核在后台组网，不能保证反向访问等功能与完整 VPN 等价。

**VPN 释放后自动恢复组网**：新版服务组件对每次已连接的会话自动启用，无需设置。旧版用户更新主包后，请在「设置」手动重装 VPN 服务组件。只有其他 VPN 接管并释放后，hppet 才会尝试恢复原会话。主动断开或在首页、通知中取消恢复后，不会自动重连。等待状态只保留在服务进程内，遵循「服务随应用退出」设置。若系统要求重新授权，请手动连接。

## 公共节点监控数据来源

「配置 → 节点」弹窗展示的社区公共节点信息来自社区 Uptime Kuma 监控站
[info.qtet.cn/uptime](https://info.qtet.cn/uptime) 的 status-page API，相关实现在
[`go/internal/core/monitor.go`](go/internal/core/monitor.go)：

| 用途 | 接口 |
| --- | --- |
| 节点分组与监控项列表 | `GET https://info.qtet.cn/uptime/api/status-page/easytier` |
| 在线心跳、延迟与 24h 可用率 | `GET https://info.qtet.cn/uptime/api/status-page/heartbeat/easytier` |

界面通过 `go/internal/core` 的 `monitor` 模块获取加工后的数据；会过滤官网 / 文档 / web 控制台分组、`[web]` 前缀项以及地址被打码的节点，
只保留带 `tcp://` / `udp://` 地址的可连接节点。接口可用性由该监控站决定，站点不可用时节点列表会为空。

## 项目结构

```text
go/                 Go 版主程序（当前实现）
  internal/app/     界面：页面、组件、主题与拖拽交互
  cmd/hppet-remote/ Windows 查看和被控进程
  internal/remote/  进程通信、信令协议与网络范围
  internal/core/    业务逻辑：配置、内核、监控、更新、组网
  build/windows/    Windows 安装升级扩展与隔离回归测试
  modules/          mygo 原生模块（androidbridge 等）
  resources/        打包资源
  dist/             构建产物
remote/             TailRTC、Windows 采集解码、Android 接收组件及构建脚本
android/
  vpn-service/      服务包 com.ylk.hppet.vpn（VpnService、内核、TUN）
  shared/           服务包共用的 AIDL / 工具代码
ci/                 NSIS 安装包脚本等构建辅助
updates/            桌面更新清单（备用端点）
assets/             应用图标
```

## 开发

### 桌面

Windows x64 完整包需先在仓库根目录运行 `pwsh -File remote/build.ps1`，再执行下方 MyGO 构建命令。更改远程组件后请重新运行脚本。所需工具、测试和许可证见 [远程组件说明](remote/README.md)。

```bash
cd go
go tool mygo build                 # 构建当前平台，产物在 dist/<os>-<arch>/
go tool mygo build -skip-installer # 跳过 NSIS 安装包
```

Windows 上创建虚拟网卡和注册开机自启任务需要管理员权限。开机自启在当前用户登录时通过计划任务 `hppet-autostart` 启动，允许使用电池供电，运行时间不限。安装或启动新版时会修复已启用的旧任务，保持未开启或手动禁用的任务原样。

Linux 桌面端支持 X11 和 Wayland。开机自启使用 `~/.config/autostart/hppet.desktop`。

「静默启动」只在登录自启（`--autostart`）时把窗口隐藏到托盘。手动启动仍显示主窗口。「启动后自动连接」独立生效，在内核和权限就绪时连接上次使用的配置。

### Android

前置要求：

- JDK 17（Android Studio 自带 JBR 即可）
- Android SDK 36 和 NDK 27.2.12479018
- Go 1.27+、Python 3.9+、CMake 3.22+、Ninja、tar 和 curl

构建 APK：

```bash
python3 remote/android/build.py             # 仓库根目录，Windows 可用 python
cd go
go tool mygo build -platform android/amd64   # 模拟器（x86_64）
go tool mygo build -platform android/arm64   # 真机
```

两个架构会输出同名 APK，请在构建第二个架构前另存第一个。修改原生接收组件后重新运行构建脚本。签名由 `mygo.json` 的 `android.keystore` 配置，未配置时使用 debug 签名。主包和 VPN 服务包需要相同签名。更新 VPN 源码或更换签名时，在 android 目录执行 `./gradlew :vpn-service:assembleRelease`，将生成的 vpn-service-release.apk 复制到下述 assets 目录并命名为 vpn-service.apk，再构建主包。

Android 使用双包架构：

- 主包 `com.ylk.hppet`：负责 UI、配置、节点展示和安装引导；
- 服务包 `com.ylk.hppet.vpn`：持有 `VpnService`、EasyTier 内核、TUN、通知和路由监测，**没有桌面图标**；
- 服务包源码在 `android/vpn-service`，构建产物 `vpn-service.apk` 内置在
  `go/modules/androidbridge/kotlin/src/main/assets/`，但**不会在应用启动时自动安装**；
  用户需要在「设置 → VPN 服务组件」里手动点安装；
- 主包被划掉或被 Flyme 强杀时，服务包仍可继续组网；点主包「断开连接」会停止服务包；勾选「服务随应用退出」后，主包退出会通知服务包停止；
- 卸载主包会停止 VPN，并弹出通知引导用户卸载服务包（Android 不允许一个应用静默卸载另一个应用）。

主包内置 fork 的 EasyTier 内核，不需要在应用内下载或切换内核。开始新连接时，如果内核摘要变化，主包会先重启仍持有旧库的空闲服务进程。接管已有会话时不会为更新内核强制重启服务。


## 编译内核（独立仓库）

0.3 使用独立的 `EasyTier-fastp2p` fork。修改 fork 后需要重新编译、同步以下文件，再构建 Go 客户端；单独更新 FastP2P 参考仓库或只打包客户端不会更新内核。

| 目标 | fork 的 `target/<目标>/release/` 产物 | 主仓库目标目录 |
| --- | --- | --- |
| `aarch64-linux-android` | `libeasytier_android_jni.so` | `go/internal/core/embedded/arm64-v8a/` |
| `x86_64-linux-android` | `libeasytier_android_jni.so` | `go/internal/core/embedded/x86_64/` |
| `x86_64-pc-windows-msvc` | `easytier-core.exe`、`easytier-cli.exe` | `go/internal/core/embedded/windows_amd64/` |

在 fork 根目录执行（Android 需要配置 NDK、`LIBCLANG_PATH` 和对应架构的 bindgen 头文件路径）：

```bash
cargo test --locked -p easytier-core --lib
cargo ndk -t x86_64 -P 24 build --locked --release -p easytier-android-jni
cargo ndk -t arm64-v8a -P 24 build --locked --release -p easytier-android-jni
cargo build --locked --release --target x86_64-pc-windows-msvc -p easytier --bin easytier-core --bin easytier-cli
```

### 独立的上游版本构建

[xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel) 还提供上游 tag 的独立构建，不会自动包含本地 fork 修改：

- **Build EasyTier FFI**：编译 `libeasytier_ffi.so`，发布 `ffi-<tag>` Release
- **Build EasyTier JNI**：编译 `libeasytier_android_jni.so`，发布 `kernel-<tag>` Release

JNI 对 EasyTier v2.6.x 会在构建时把 `easytier-ffi` 静态合并进 JNI，因此运行时不需要额外的 FFI sidecar。

手动触发方式：

1. 打开 `xhaoh94/hppet_kernel` 的 **Actions → Build EasyTier JNI → Run workflow**
2. 填入 EasyTier tag，例如 `v2.7.1`
3. 构建完成后自动创建 `kernel-v2.7.1` Release，包含三个 ABI 的 JNI、`manifest.json` 和 `SHA256SUMS.txt`

## 应用发布

通过 GitHub Actions 的 `Build All Platforms` workflow（`.github/workflows/build-all.yml`）手动触发，本地不需要构建或上传：

```bash
gh workflow run build-all.yml --ref main \
  -f signed=true -f release=true -f draft=false -f version=0.3.4
```

- 版本号读取自 `go/mygo.json`，输入的 `version` 用于校验一致
- Windows：`hppet-setup-<版本>-amd64.exe` 及其 `.sig`，另附 `hppet-remote-source-<版本>.zip`
- Linux：`hppet-linux-x86_64.AppImage` 及其 `.sig`，另附 `hppet-<版本>-linux-amd64.tar.gz`、`install.sh`、`PKGBUILD` 与图标
- Android：`hppet-android-arm64-release.apk`、`hppet-android-x86_64-release.apk`，另附 `hppet-remote-android-source-<版本>.zip`
- 各平台 job 先创建草稿 Release；`summary` job 生成 `latest.json`（含 `windows-x86_64` 与 `linux-x86_64`）与 `SHA256SUMS.txt`，在 `draft=false` 时正式发布并同步 `updates/latest.json`

需要在 GitHub Secrets 中配置 `ANDROID_KEYSTORE_BASE64`、`ANDROID_STORE_PASSWORD`、`ANDROID_KEY_ALIAS`、`ANDROID_KEY_PASSWORD`、`TAURI_SIGNING_PRIVATE_KEY`、`TAURI_SIGNING_PRIVATE_KEY_PASSWORD`。`draft=true` 时只创建草稿，确认后手动 `gh release edit app-v<版本> --draft=false --latest` 并同步 `updates/latest.json`。

Windows 安装包由 MyGo 调用 NSIS 生成，输出在 `go/dist/windows-amd64/`。`go/mygo.json` 的 `windows.installerInclude` 引入 [installer.nsh](go/build/windows/installer.nsh)。`ci/installer.nsi` 仅用于旧客户端。

发布前可在 Windows、PowerShell 7 和 NSIS 3.13 环境下，从仓库根目录运行 `pwsh -File go/build/windows/test-installer.ps1`。脚本从项目锁定的 MyGo 版本生成安装模板，用临时程序、目录和独立的 HKCU 测试项验证升级与卸载，无需修改已安装的 hppet 或系统自启任务。


## 应用更新

应用启动时会静默检查一次更新，也可以在「设置 → 应用版本」手动检查。

### 桌面

桌面更新清单按顺序尝试：

1. `https://github.com/xhaoh94/hppet/releases/latest/download/latest.json`
2. `https://raw.githubusercontent.com/xhaoh94/hppet/main/updates/latest.json`
3. `https://cdn.jsdelivr.net/gh/xhaoh94/hppet@main/updates/latest.json`

清单包含当前平台的下载地址与 minisign 签名，下载后先校验签名再安装：
Windows 运行安装包（`/P /UPDATE /R`，安装完成后自动重启），Linux 直接替换当前 AppImage。

发布 0.3 时，`latest.json` 中的 `platforms.windows-x86_64` 指向该次构建的 **NSIS 安装包**（例如 `hppet-setup-0.3.4-amd64.exe`），`platforms.linux-x86_64` 指向 **AppImage**（`hppet-linux-x86_64.AppImage`），并分别填写对应安装包的 minisign 签名。0.2 的更新器可以直接调用 Windows 安装包。

- 安装器优先沿用 0.2 卸载项 `hppet` 记录的原目录，包括自定义路径。升级后仅保留 `com.ylk.hppet` 卸载项，后续更新继续使用该目录。
- 两个版本已分别登记时，合并到 0.2 目录并清理另一目录的程序文件。保留用户其他文件和 `%APPDATA%\com.ylk.hppet` 下的配置。
- 无法确认原目录时会停止自动升级。可从托盘退出 hppet，手动运行安装包并选中已有主程序的目录。文件仍被占用时也会停止安装。

### Android

- 更新包来自 GitHub Release 中最新的 `app-v*` 正式版本
- 优先使用 `hppet-android-universal-release.apk`；没有时按设备 ABI 回退到 `hppet-android-arm64-release.apk` / `hppet-android-x86_64-release.apk`
- 下载在应用内完成并写入应用私有目录，完成后校验 Release 资产公布的 SHA-256
- 安装时打开系统安装器，首次需要允许 hppet 安装未知应用
- 发布新版本时必须同步更新 `go/mygo.json` 的 `version` 与 `android.versionCode`；为兼容 0.2.x 的旧 `versionCode`，使用 `major×1000000 + minor×10000 + patch×100`（例如 0.3.4 为 `30400`），否则 Android 会按降级拒绝覆盖安装
- `go/mygo.json` 的 `android.launcherAlias` 固定为旧版启动入口 `dev.cpui.CpuiActivity`，用于保留并刷新 0.2.x 桌面快捷方式的名称和图标，避免升级后仍显示旧名称或出现重复图标

## 安卓端已知限制

- 暂不支持「无 TUN 模式」；该选项在安卓配置页已隐藏
- 暂未实现系统开机自启；目前是「打开应用后自动连接上次配置」
- 目前以单实例方式运行，多配置同时组网尚未开放
- 安卓端切换内核后会自动重启服务组件并断开当前组网；重新连接即可
- 安卓端支持 EasyTier 2.6.0 及以上版本；2.6.x 的 FFI 已在 JNI 构建时静态合并，无需额外下载 sidecar
- 安卓端运行日志面板暂只显示 hppet 事件；EasyTier 详细日志可用 `adb logcat -s EasyTier-JNI` 查看
- Linux 首次连接需要一次 pkexec 授权以给内核设置 `CAP_NET_ADMIN`，之后免密

## 许可证

本项目使用 MIT 许可证，详见 [LICENSE](LICENSE)。

EasyTier 使用 LGPL-3.0 许可证，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 相关项目与第三方组件

- [EasyTier](https://github.com/EasyTier/EasyTier)：组网内核，LGPL-3.0。
- [hppet_kernel](https://github.com/xhaoh94/hppet_kernel)：EasyTier FFI 与 Android JNI 的独立构建仓库。
- [mygo](https://github.com/egoist/mygo)：桌面与 Android 应用框架。
- [TailRemote](https://github.com/LewisOrton/tailremote)：远程桌面使用的 TailRTC 及 Windows 采集、输入组件来源，AGPL-3.0。
- [Mbed TLS](https://github.com/Mbed-TLS/mbedtls)：远程组件 DTLS 使用的加密库，Apache-2.0。
- [FFmpeg](https://ffmpeg.org/)：H.265 / AV1 软件编解码依赖。
- [Uptime Kuma](https://github.com/louislam/uptime-kuma)：社区公共节点监控页 `info.qtet.cn/uptime` 使用的监控系统。
- [Mihomo](https://github.com/MetaCubeX/mihomo)：`type: easytier` 代理出站兼容的参考实现。
- [NSIS](https://nsis.sourceforge.io/)：Windows 安装包制作工具。

完整第三方许可与声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
