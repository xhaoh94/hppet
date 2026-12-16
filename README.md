# hppet

EasyTier 组网客户端，基于 Tauri 2 + React 19，支持 Windows、Linux 与 Android。

仓库：https://github.com/xhaoh94/hppet

下载：[GitHub Releases](https://github.com/xhaoh94/hppet/releases)

## 功能

- 多套 EasyTier 网络配置，支持导入 / 导出
- 社区公共节点监控与一键加入
- 节点列表支持自定义显示列、NAT 类型中文显示，统一统计已组网节点数
- 节点卡片、配置卡片与配置弹窗内的初始节点支持拖拽调整顺序
- 连接状态、虚拟 IP、节点列表、运行日志；启动自动连接后会立即刷新一次状态
- 内核版本管理（Windows / Linux / Android，稳定版 / 预览版），桌面端可自定义内核下载目录，切换目录时自动迁移已下载内核
- Android 在线下载 / 切换 EasyTier 内核（2.6.0+）
- 开机自启、静默启动、启动后自动连接（Windows / Linux）
- Android 8.0+（API 26），VpnService 组网，内核按需在线下载（稳定版 / 预览版）；自动把网络中其它节点广播的子网代理网段加入 VpnService 路由
- Android v2.7+ 内核支持原生事件驱动的路由更新（代理网段 / DHCP 地址 / 节点变化），不做轮询兜底；旧内核仅应用启动时获取的一次路由快照（DHCP 需使用固定虚拟 IP）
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
[`src-tauri/src/monitor.rs`](src-tauri/src/monitor.rs)：

| 用途 | 接口 |
| --- | --- |
| 节点分组与监控项列表 | `GET https://info.qtet.cn/uptime/api/status-page/easytier` |
| 在线心跳、延迟与 24h 可用率 | `GET https://info.qtet.cn/uptime/api/status-page/heartbeat/easytier` |

前端通过 Tauri command `fetch_monitor_nodes`（`src/lib/api.ts` 中的 `api.nodes()`）获取加工后的数据；
后端会过滤官网 / 文档 / web 控制台分组、`[web]` 前缀项以及地址被打码的节点，
只保留带 `tcp://` / `udp://` 地址的可连接节点。接口可用性由该监控站决定，站点不可用时节点列表会为空。

## 开发

```bash
npm install
npm run dev            # 仅前端
npm run tauri dev      # Windows / Linux 桌面端
npm run build          # 前端生产构建
```

### Linux 桌面

Ubuntu / Debian 需要先安装 Tauri 依赖：

```bash
sudo apt update
sudo apt install -y build-essential curl wget file libssl-dev libgtk-3-dev libwebkit2gtk-4.1-dev libayatana-appindicator3-dev librsvg2-dev patchelf pkg-config libcap2-bin
```

开发运行：

```bash
npm install
npm run tauri dev
```

Arch Linux 等价依赖：

```bash
sudo pacman -S --needed base-devel nodejs npm rust pkgconf webkit2gtk-4.1 libayatana-appindicator patchelf libcap
```

构建安装包：

```bash
npx tauri build --bundles deb,appimage   # Debian / Ubuntu
npx tauri build --bundles appimage       # Arch / 其他发行版
```

Linux 下下载内核会自动选择 `easytier-linux-<arch>-*.zip`，并给 `easytier-core`、`easytier-cli` 设置可执行权限。创建 TUN 需要 `CAP_NET_ADMIN`：首次连接时 hppet 会通过一次 `pkexec` 把内核安装到 `/usr/local/lib/hppet/engines/`，设置 `cap_net_admin+ep`，之后启动应用和连接都不再询问密码；切换内核版本时需要重新授权一次。没有权限时也可以使用配置里的「无 TUN 模式」。

Linux 同时支持 X11 和 Wayland，GTK/WebKit 会自动选择当前桌面后端；开机自启使用 `~/.config/autostart/hppet.desktop`，默认静默启动，可在「设置 → 启动与常驻」关闭。托盘依赖桌面环境提供 AppIndicator，缺少托盘支持时应用窗口和组网功能仍可正常使用。

## Android 构建

前置要求：

- JDK 17（Android Studio 自带 JBR 即可）
- Android SDK + NDK（本项目使用 NDK 27）
- Rust Android targets：`aarch64-linux-android`、`x86_64-linux-android`
- `cargo-ndk`
- `protoc`（构建 EasyTier JNI 时需要）
- `libclang`（构建 EasyTier JNI 时需要）

构建调试 APK：

```bash
npx tauri android build --debug --apk --target x86_64   # 模拟器
npx tauri android build --debug --apk --target aarch64  # 真机
```

主包构建任务会自动构建 `vpn-service` 模块并把服务包放进 `assets/vpn-service.apk`：

```bash
cd src-tauri/gen/android
./gradlew :vpn-service:assembleDebug
```

Android 从 0.1.11 起使用双包架构：

- 主包 `com.ylk.hppet`：只负责 UI、配置、节点展示和安装引导；
- 服务包 `com.ylk.hppet.vpn`：持有 `VpnService`、EasyTier 内核、TUN、通知和路由监测，**没有桌面图标**；
- 服务包构建产物会自动内置到主包 `assets/vpn-service.apk`，但**不会在应用启动时自动安装**；用户需要在「设置 → VPN 服务组件」里手动点安装；
- 主包被划掉或被 Flyme 强杀时，服务包仍可继续组网；点主包「断开连接」会停止服务包；勾选「服务随应用退出」后，主包退出会通知服务包停止；
- 卸载主包会停止 VPN，并弹出通知引导用户卸载服务包（Android 不允许一个应用静默卸载另一个应用）。

服务包**不内置内核**。首次连接前仍然需要在主包设置中下载并选择内核；连接时主包通过 Binder 文件描述符把内核传给服务包，服务包保存到自己的私有目录再加载。切换内核后会自动重启服务组件并断开当前连接，重新连接即可，不需要退出整个应用。

内核产物仍发布在独立仓库 [xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel) 的 `kernel-v*` Release 中，频道按 EasyTier 官方 Release 的预发布标记区分稳定版 / 预览版。

## 编译内核（独立仓库）

EasyTier 的 FFI 和 Android JNI 统一在 [xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel) 构建，主仓库不再构建内核。

- **Build EasyTier FFI**：编译 `libeasytier_ffi.so`，发布 `ffi-<tag>` Release
- **Build EasyTier JNI**：编译 `libeasytier_android_jni.so`，发布 `kernel-<tag>` Release

JNI 对 EasyTier v2.6.x 会在构建时把 `easytier-ffi` 静态合并进 JNI，因此运行时不需要额外的 FFI sidecar。Android 客户端从 `hppet_kernel` 的 `kernel-*` Release 下载内核。

手动触发方式：

1. 打开 `xhaoh94/hppet_kernel` 的 **Actions → Build EasyTier JNI → Run workflow**
2. 填入 EasyTier tag，例如 `v2.7.1`
3. 构建完成后自动创建 `kernel-v2.7.1` Release，包含三个 ABI 的 JNI、`manifest.json` 和 `SHA256SUMS.txt`

如需本地重新编译 JNI，请使用 EasyTier 官方仓库的 `easytier-contrib/easytier-android-jni`：

```bash
cd EasyTier/easytier-contrib/easytier-android-jni
cargo ndk -t x86_64 -o target/android build --release
cargo ndk -t arm64-v8a -o target/android build --release
```

构建时需设置 `PROTOC`、`LIBCLANG_PATH`，并为 bindgen 提供 NDK 头文件路径
（`BINDGEN_EXTRA_CLANG_ARGS_<target>`）。详见 EasyTier 仓库说明。

## 应用发布

三平台的 GitHub Actions 构建、签名、产物整理和 GitHub Release 创建流程，见
[docs/RELEASE.md](docs/RELEASE.md)。

`Build All Platforms` workflow 只手动触发并上传构建产物，**不会自动创建 Release**；
只有维护者明确确认后，才按文档手动发布。

## 应用更新

> 正式发布流程、签名 Secrets 和产物命名见 [docs/RELEASE.md](docs/RELEASE.md)；
> 以下仅说明客户端更新机制。

应用启动时会静默检查一次更新，也可以在「设置 → 应用版本」手动检查。

### Android

- 更新包来自 GitHub Release 中最新的 `app-v*` 正式版本
- 优先使用 `hppet-android-universal-release.apk`；没有时按设备 ABI 回退到 `hppet-android-arm64-release.apk` / `hppet-android-x86_64-release.apk`
- 下载由 Android `DownloadManager` 完成，切后台、锁屏或暂时离开应用都会继续下载，完成后留在通知栏
- 安装时打开系统安装器，首次需要允许 hppet 安装未知应用
- 发布新版本时必须递增应用版本，Tauri 生成的 `versionCode` 才会递增；否则 Android 会拒绝覆盖安装

### 桌面

桌面端使用 Tauri updater 自动更新，更新清单是仓库 main 分支的 `updates/latest.json`，配置中同时使用了 raw.githubusercontent.com 和 jsDelivr 镜像。

发布桌面更新：

1. 使用签名私钥构建（私钥默认在本机 `~/.tauri/hppet-updater.key`，不要提交到仓库）：

   ```bash
   export TAURI_SIGNING_PRIVATE_KEY="$(cat ~/.tauri/hppet-updater.key)"
   export TAURI_SIGNING_PRIVATE_KEY_PASSWORD=""
   npx tauri build --bundles nsis
   ```

2. 把安装包和同名 `.sig` 上传到 GitHub Release。Windows 对应 NSIS `setup.exe`，macOS 对应 `.app.tar.gz`，Linux 对应 AppImage。
3. 更新 `updates/latest.json`，在 `platforms` 中填入对应平台的安装包 URL 和 `.sig` 文件内容。支持的平台键包括 `windows-x86_64`、`darwin-x86_64`、`darwin-aarch64`、`linux-x86_64`。
4. 提交并推送 `updates/latest.json` 到 main 分支，客户端即可检查到新版本。

`bundle.createUpdaterArtifacts` 已开启，因此桌面发布构建必须提供签名私钥；普通开发构建不受影响。

## 构建产物

GitHub Releases 和本地 `releases/` 目录包含已构建的测试包：

- `hppet-android-arm64-release.apk`：真机（arm64-v8a），使用 debug keystore 签名，可直接安装测试
- `hppet-android-x86_64-release.apk`：模拟器（x86_64）
- 发布热更新时建议额外构建 universal APK：`npx tauri android build --apk`，并把产物命名为 `hppet-android-universal-release.apk`；客户端会优先使用它。主 APK 只多内置一个不含内核的服务包，产物体积变化不大。

Android JNI 内核产物在独立仓库 [hppet_kernel](https://github.com/xhaoh94/hppet_kernel) 的 `kernel-v*` Release 中，包含各 ABI 的 `libeasytier_android_jni.so`、`manifest.json` 和 `SHA256SUMS.txt`；FFI 产物在同一个仓库的 `ffi-v*` Release。

正式发布使用 GitHub Actions 配置的 release keystore 签名，不再使用 debug keystore。

## 安卓端已知限制

- 暂不支持「无 TUN 模式」；该选项在安卓配置页已隐藏
- 暂未实现系统开机自启；目前是「打开应用后自动连接上次配置」
- 目前以单实例方式运行，多配置同时组网尚未开放
- 安卓端切换内核后会自动重启服务组件并断开当前组网；重新连接即可
- 安卓端支持 EasyTier 2.6.0 及以上版本；2.6.x 的 FFI 已在 JNI 构建时静态合并，无需额外下载 sidecar
- 安卓端运行日志面板暂只显示 hppet 事件；EasyTier 详细日志可用 `adb logcat -s EasyTier-JNI` 查看
- Linux 首次连接需要一次 pkexec 授权以安装 `CAP_NET_ADMIN` 内核，之后免密；托盘依赖桌面环境的 AppIndicator 支持

## 许可证

本项目使用 MIT 许可证，详见 [LICENSE](LICENSE)。

EasyTier 使用 LGPL-3.0 许可证，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
