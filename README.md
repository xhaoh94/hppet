# hppet

EasyTier 组网客户端，使用 Go + [mygo](https://github.com/egoist/mygo) 编写，支持 Windows、Linux 与 Android。

仓库：https://github.com/xhaoh94/hppet

下载：[GitHub Releases](https://github.com/xhaoh94/hppet/releases)

## 功能

- 多套 EasyTier 网络配置，支持导入 / 导出
- 社区公共节点监控与一键加入
- 节点列表支持 NAT 类型中文显示，统一统计已组网节点数
- 节点卡片、配置卡片与配置弹窗内的初始节点支持拖拽调整顺序
- 连接状态、虚拟 IP、节点列表、运行日志；启动自动连接后会立即刷新一次状态
- 开机自启、静默启动、启动后自动连接（Windows / Linux）
- Android 8.0+（API 26），VpnService 组网，内核按需在线下载（稳定版 / 预览版）；自动把网络中其它节点广播的子网代理网段加入 VpnService 路由
- Android 启动时最多等待 30 秒获取 DHCP 地址，使用固定地址时跳过等待。支持事件的内核会在运行期间更新代理网段和虚拟 IP，地址冲突恢复后重新绑定 TUN。旧内核只应用启动时的路由快照。
- 客户端按事件刷新节点，并在运行期间每 15 秒核对一次中转路由。安卓应用进入后台时暂停定时核对。
- 深色 / 浅色 / 跟随系统主题

## 与代理软件共用组网（Android）

同一用户只能有一个系统 VPN。其他应用已在使用 VPN 时，hppet 会拦截手动连接和启动自动连接，不会主动接管。要在代理运行期间访问组网设备，代理软件需支持 `main(config)` 形式的 JavaScript 扩展脚本和兼容 Mihomo 的 `type: easytier` 出站。

1. 打开 hppet「配置」中的已有配置，选择「导出脚本」。检查虚拟网段；DHCP 配置可以在组网运行时读取实际地址，也可以手动填写。远端子网按需填写，不要把本机发布的局域网或默认路由填进去。
2. 在代理软件中导入或粘贴脚本，关联当前配置或订阅并应用，使用规则模式。已有其他脚本时需自行合并。**脚本包含网络密钥，请勿上传或公开分享。**
3. 若目标位于 `10.0.0.0/8`、`172.16.0.0/12` 或 `192.168.0.0/16`，请检查 VPN 的私有地址绕过和排除路由。优先为目标网段添加例外；不支持例外时，关闭「绕过私有路由地址」并按提示重启 VPN。关闭后其他局域网流量也会由代理规则处理，请检查相应的直连规则。
4. 手机首次发起匹配的访问时，Mihomo 才会按需启动 EasyTier 出站。请访问另一节点虚拟 IP 上已开启的 TCP 服务（如网页或远程桌面），不要只测 Ping。此时不是 hppet 内核在后台组网，不能保证反向访问等功能与完整 VPN 等价。

**VPN 释放后自动恢复组网**：新版服务组件对每次已连接的会话自动启用，无需设置。旧版用户更新主包后，请在「设置」手动重装 VPN 服务组件。只有其他 VPN 接管并释放后，hppet 才会尝试恢复原会话。主动断开或在首页、通知中取消恢复后，不会自动重连。等待状态只保留在服务进程内，遵循「服务随应用退出」设置。若系统要求重新授权，请手动连接。

## 公共节点监控数据来源

「节点」页展示的社区公共节点信息**并非本项目自建监控**，而是读取社区 Uptime Kuma 监控站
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
  internal/core/    业务逻辑：配置、内核、监控、更新、组网
  build/windows/    Windows 安装升级扩展与隔离回归测试
  modules/          mygo 原生模块（androidbridge 等）
  resources/        打包资源
  dist/             构建产物
android/
  vpn-service/      服务包 com.ylk.hppet.vpn（VpnService、内核、TUN）
  shared/           服务包共用的 AIDL / 工具代码
ci/                 NSIS 安装包脚本等构建辅助
updates/            桌面更新清单（备用端点）
assets/             应用图标
```

## 开发

### 桌面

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
- Android SDK + NDK
- Go 1.27+

构建 APK：

```bash
cd go
go tool mygo build -platform android/amd64   # 模拟器（x86_64）
go tool mygo build -platform android/arm64   # 真机
```

签名通过 `mygo.json` 的 `android.keystore` 配置；未配置时使用 debug 签名。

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
  -f signed=true -f release=true -f draft=false -f version=0.3.1
```

- 版本号读取自 `go/mygo.json`，输入的 `version` 用于校验一致
- Windows：`hppet-setup-<版本>-amd64.exe` 及其 `.sig`
- Linux：`hppet-linux-x86_64.AppImage` 及其 `.sig`，另附 `hppet-<版本>-linux-amd64.tar.gz`、`install.sh`、`PKGBUILD` 与图标
- Android：`hppet-android-arm64-release.apk`、`hppet-android-x86_64-release.apk`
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

发布 0.3 时，`latest.json` 中的 `platforms.windows-x86_64` 指向该次构建的 **NSIS 安装包**（例如 `hppet-setup-0.3.1-amd64.exe`），`platforms.linux-x86_64` 指向 **AppImage**（`hppet-linux-x86_64.AppImage`），并分别填写对应安装包的 minisign 签名。0.2 的更新器可以直接调用 Windows 安装包。

- 安装器优先沿用 0.2 卸载项 `hppet` 记录的原目录，包括自定义路径。升级后仅保留 `com.ylk.hppet` 卸载项，后续更新继续使用该目录。
- 两个版本已分别登记时，合并到 0.2 目录并清理另一目录的程序文件。保留用户其他文件和 `%APPDATA%\com.ylk.hppet` 下的配置。
- 无法确认原目录时会停止自动升级。可从托盘退出 hppet，手动运行安装包并选中已有主程序的目录。文件仍被占用时也会停止安装。

### Android

- 更新包来自 GitHub Release 中最新的 `app-v*` 正式版本
- 优先使用 `hppet-android-universal-release.apk`；没有时按设备 ABI 回退到 `hppet-android-arm64-release.apk` / `hppet-android-x86_64-release.apk`
- 下载在应用内完成并写入应用私有目录，完成后校验 Release 资产公布的 SHA-256
- 安装时打开系统安装器，首次需要允许 hppet 安装未知应用
- 发布新版本时必须递增应用版本，`versionCode` 才会递增；否则 Android 会拒绝覆盖安装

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
