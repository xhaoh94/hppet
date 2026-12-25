# hppet 安卓远程接收组件

Android 8.0 及以上，支持 arm64-v8a 和 x86_64。手机负责查看和控制 Windows 主显示器。Windows 端的设置和连接范围见 [项目说明](https://github.com/xhaoh94/hppet)。

## 独立构建

安装 Go（版本见 go/go.mod）、Python 3.9+、CMake 3.22+、Ninja、tar 和 curl。设置 ANDROID_NDK_HOME 指向 NDK 27.2.12479018。也可设置 ANDROID_HOME，脚本默认在其 ndk 子目录中查找此版本。从仓库根目录或随包源码解压目录执行以下命令。

```sh
python3 remote/android/build.py
```

- 默认构建两个架构。只构建一种时追加 `--arch arm64` 或 `--arch amd64`。Windows 可将 python3 换成 python。
- 脚本校验 target/remote/cache/mbedtls-3.6.4.tar.bz2 的 SHA-256 为 `ec35b18a6c593cf98c3e30db8b98ff93e8940a8c4e690e66b41dfc011d678110`。随包源码已附该文件，仓库首次构建时从 Mbed TLS 的 GitHub Release 获取。
- 产物为 go/modules/androidbridge/kotlin/src/main/jniLibs 下各 ABI 的 libhppetremote.so 和 assets/hppet-remote-android-source.zip。接收进程仅用 Go 标准库、本地管道协议和随附的 C 代码。升级 C 库或配置后，请清理 Go 构建缓存或使用新的 GOCACHE，以便 cgo 重新链接。
- 构建整个 APK 还需完整 hppet 仓库、Android SDK 36、JDK 17+。在 go 目录运行 `go tool mygo build -platform android/arm64`，模拟器使用 android/amd64。保留 mygo.json 的 extractNativeLibs 设置。不同架构默认输出同名文件，请在第二次构建前复制。

## 会话和进程

主应用在前台完成 TLS 1.3 和 OPAQUE 登录。认证后用系统安装目录中的 PIE 可执行文件启动一次接收进程。该文件使用系统要求的 lib*.so 命名，主应用不加载该库。子进程通过 cgo 调用 TailRTC C 库，仅处理选定本机地址和电脑地址间的媒体和控制通道。密码不会写入启动参数或传给子进程。

标准输入输出仅供两个进程交换带长度上限的 SDP、H.264、H.265 或 AV1 视频帧、统计、按键与指针事件和关键帧请求。Go 端通过安卓桥按所选编码调用 MediaCodec（`video/avc`、`video/hevc`、`video/av01`），把解码结果整理为 NV12，交给 MyGO Bitmap 显示。设备需有对应的系统解码器。连接时协商编码，会话中更换编码将在下次连接生效。仅观看时两端均禁用输入。退出页面或进入后台会结束会话。VPN 组件只负责组网，局域网直连无需安装它。

## 许可证与源码

接收进程 go/cmd/hppet-receiver、remote/android 和 TailRTC 按 [GNU AGPL-3.0](../upstream/LICENSE) 交付。TailRTC 来自 [TailRemote](https://github.com/LewisOrton/tailremote/tree/f35f2523b973c085f096e1505306072e11428e99)。hppet 于 2026-12-23 加入接收、H.264、H.265 和 AV1 重组、反馈和地址限制，适配 Android NDK 与系统随机数接口。Mbed TLS 以 Apache-2.0 许可静态链接。管道接口保留仓库 [MIT 许可](../../LICENSE)。见 [第三方声明](../../THIRD_PARTY_NOTICES.md)。

「远程」页可导出本机接收组件对应源码。正式版还应随同一版本 APK 发布 hppet-remote-android-source-版本号.zip，并在连接中保留被控端对应源码的网络入口。修改版分发者需提供自己的可用地址和修改说明。

按 AGPL 第 1、5、6、13 条核查，主程序保留 MIT 许可，接收进程单独编译且不与主程序共享指针。双方通过专用协议交换编码视频和控制数据，生命周期也有关联。单独进程不足以确定双方一定属于独立作品。发行前应复核整个 APK 是否构成组合作品，若适用则需同时满足整体源码、安装信息和各依赖再分发要求。此说明为工程核查，未作法律认定。
