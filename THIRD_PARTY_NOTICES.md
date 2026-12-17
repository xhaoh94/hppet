# 第三方组件声明

本项目包含或链接以下第三方开源组件。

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