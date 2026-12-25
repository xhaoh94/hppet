# 第三方组件声明

本项目包含或链接以下第三方开源组件。

## Windows、Linux 和 Android 远程桌面组件

- [TailRemote](https://github.com/LewisOrton/tailremote/tree/f35f2523b973c085f096e1505306072e11428e99) 的 TailRTC、Windows 采集、编码和输入部分，以及 Linux 软件编码、键码表和 Wayland 协议定义采用 [GNU AGPL v3.0](remote/upstream/LICENSE)。hppet 对接收端、网络范围、桌面权限和进程通信进行了修改。详见 [组件说明](remote/README.md) 和 [上游声明](remote/upstream/THIRD_PARTY_LICENSES.md)。
- [Mbed TLS 3.6.4](https://github.com/Mbed-TLS/mbedtls/releases/tag/mbedtls-3.6.4) 以 Apache-2.0 许可静态链接到 Windows 的 hppet-media.dll、Linux Dev 的 hppet-remote 和 Android 的 libhppetremote.so。源码压缩包保留其 LICENSE。
- [bytemare/opaque v0.18.0](https://github.com/bytemare/opaque/tree/v0.18.0) 采用 MIT 许可，用于本机注册与固定密码认证。其上游说明该实现尚未经过独立审计。
- [MyGO](https://github.com/egoist/mygo) v1.0.0-beta.14 采用 MIT 许可。Windows 远程进程用到的 Go 依赖源码及各自许可证在随包提供的 hppet-remote-source.zip 的 go/vendor 中。

- H.265 和 AV1 可选用系统安装的 [FFmpeg](https://ffmpeg.org/legal.html) 及其编解码器。远程组件通过子进程管道调用，安装包未附带 FFmpeg。
- [Linux Dev 被控组件](remote/linux/README.md) 按 GNU AGPL-3.0 交付，使用系统的 libwayland-client、libsystemd 和 x264 或 OpenH264。可选系统解锁使用系统的 Linux-PAM。剪贴板使用 [wlr-protocols](https://github.com/swaywm/wlr-protocols/blob/master/unstable/wlr-data-control-unstable-v1.xml) 的 data-control 定义，Wayland 协议 XML 保留上游授权声明。
- [Android 接收进程](remote/android/README.md) 通过 cgo 调用 TailRTC，按 GNU AGPL-3.0 交付。主程序和管道接口保留 MIT 许可。APK 中的 hppet-remote-android-source.zip 提供接收组件源码、构建脚本、许可和修改声明，可从「远程」页面导出。

## EasyTier

- 项目主页：https://github.com/EasyTier/EasyTier
- 使用版本：v2.7.1（安卓 JNI 组件）；v2.6.x JNI 构建时静态合并 `easytier-ffi`
- 许可证：GNU Lesser General Public License v3.0（LGPL-3.0）
- 使用方式：安卓端通过 `libeasytier_android_jni.so` 动态加载，未修改 EasyTier 源代码。
- 源码获取：https://github.com/EasyTier/EasyTier/tree/v2.7.1
- 许可证全文：[android/app/src/main/assets/EasyTier-LICENSE.txt](android/app/src/main/assets/EasyTier-LICENSE.txt)

EasyTier 的 JNI 库由 `easytier-contrib/easytier-android-jni` 构建，v2.6.x 会同时静态链接 `easytier-contrib/easytier-ffi`；相关源码和构建脚本均可在上述仓库获取。
如需替换或重新链接该动态库，可将自行构建的 `libeasytier_android_jni.so` 放入
`android/app/build/rust/release/<abi>/` 后重新打包。独立 FFI 构建产物见
[xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel)。
