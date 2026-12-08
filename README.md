# hppet

EasyTier 组网客户端，基于 Tauri 2 + React 19，支持 Windows、Linux 与 Android。

仓库：https://github.com/xhaoh94/hppet

下载：[GitHub Releases](https://github.com/xhaoh94/hppet/releases)

## 功能

- 多套 EasyTier 网络配置，支持导入 / 导出
- 社区公共节点监控与一键加入
- 连接状态、虚拟 IP、节点列表、运行日志
- 内核版本管理（Windows / Linux，稳定版 / 预览版）
- Android 在线下载 / 切换 EasyTier 内核（2.6.0+）
- 开机自启、启动后自动连接（Windows / Linux）
- Android 8.0+（API 26），内置 EasyTier 内核 + VpnService，无需手动选择内核文件
- 深色 / 浅色 / 跟随系统主题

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
sudo apt install -y build-essential curl wget file libssl-dev libgtk-3-dev libwebkit2gtk-4.1-dev libayatana-appindicator3-dev librsvg2-dev patchelf pkg-config
```

开发运行：

```bash
npm install
npm run tauri dev
```

Arch Linux 等价依赖：

```bash
sudo pacman -S --needed base-devel nodejs npm rust pkgconf webkit2gtk-4.1 libayatana-appindicator patchelf
```

构建安装包：

```bash
npx tauri build --bundles deb,appimage   # Debian / Ubuntu
npx tauri build --bundles appimage       # Arch / 其他发行版
```

Linux 下下载内核会自动选择 `easytier-linux-<arch>-*.zip`，并给 `easytier-core`、`easytier-cli` 设置可执行权限。创建 TUN 通常需要 root 或 `CAP_NET_ADMIN`；没有权限时可使用配置里的「无 TUN 模式」，或在终端以 root 运行。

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

EasyTier JNI 动态库已经放在：

```
src-tauri/gen/android/app/src/main/jniLibs/<abi>/libeasytier_android_jni.so
```

如需重新编译，请使用 EasyTier 官方仓库的 `easytier-contrib/easytier-android-jni`：

```bash
cd EasyTier/easytier-contrib/easytier-android-jni
cargo ndk -t x86_64 -o target/android build --release
cargo ndk -t arm64-v8a -o target/android build --release
```

构建时需设置 `PROTOC`、`LIBCLANG_PATH`，并为 bindgen 提供 NDK 头文件路径
（`BINDGEN_EXTRA_CLANG_ARGS_<target>`）。详见 EasyTier 仓库说明。

## 编译内核（GitHub Actions）

本仓库的 `.github/workflows/build-kernel.yml` **只构建 Android JNI 内核**，不需要把 EasyTier 源码复制进来。对于 v2.6.x，workflow 会在构建时把 `easytier-ffi` 静态合并进 JNI，因此运行时不需要额外的 FFI sidecar：

1. 打开 GitHub 仓库的 **Actions → Build EasyTier Kernel → Run workflow**
2. 填入 EasyTier 的 tag，例如 `v2.7.1`
3. 手动触发后，Actions 会编译 `arm64-v8a`、`armeabi-v7a`、`x86_64` 三个 ABI
4. 完成后自动创建 `kernel-v2.7.1` Release，包含各 ABI 的 `libeasytier_android_jni.so`、`manifest.json` 和 `SHA256SUMS.txt`

以后 EasyTier 发新版本，只需要重新触发一次 workflow。

### FFI 库

EasyTier 的 FFI 动态库已拆到独立仓库 [xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel) 构建：

- 仓库中的 **Build EasyTier FFI** workflow 负责编译 `libeasytier_ffi.so`
- 产物发布为 `ffi-<tag>` Release，包含各 ABI 的 `.so`、`manifest.json` 和 `SHA256SUMS.txt`
- 本仓库只保留 JNI 构建，不再发布单独的 FFI 产物

## 构建产物

GitHub Releases 和本地 `releases/` 目录包含已构建的测试包：

- `hppet-android-arm64-release.apk`：真机（arm64-v8a），约 26 MB，使用 debug keystore 签名，可直接安装测试
- `hppet-android-x86_64-release.apk`：模拟器（x86_64），约 29 MB

Android JNI 内核产物在 `kernel-v2.7.1` Release 中，包含各 ABI 的 `libeasytier_android_jni.so`、`manifest.json` 和 `SHA256SUMS.txt`。FFI 产物请见 [hppet_kernel Releases](https://github.com/xhaoh94/hppet_kernel/releases)。

正式发布前请替换为自己的 release keystore。

## 安卓端已知限制

- 暂不支持「无 TUN 模式」；该选项在安卓配置页已隐藏
- 暂未实现系统开机自启；目前是「打开应用后自动连接上次配置」
- 目前以单实例方式运行，多配置同时组网尚未开放
- 安卓端切换内核后会断开当前组网，需退出并重新打开 hppet 生效
- 安卓端支持 EasyTier 2.6.0 及以上版本；2.6.x 的 FFI 已在 JNI 构建时静态合并，无需额外下载 sidecar
- 安卓端运行日志面板暂只显示 hppet 事件；EasyTier 详细日志可用 `adb logcat -s EasyTier-JNI` 查看
- Linux 创建 TUN 通常需要 root / CAP_NET_ADMIN；托盘依赖桌面环境的 AppIndicator 支持

## 许可证

本项目使用 MIT 许可证，详见 [LICENSE](LICENSE)。

EasyTier 使用 LGPL-3.0 许可证，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
