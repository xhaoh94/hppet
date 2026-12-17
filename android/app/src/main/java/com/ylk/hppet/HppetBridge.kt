package com.ylk.hppet

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import java.io.File

/**
 * Rust JNI 入口：所有方法都由 `hppet_ui::platform::android::AndroidVpn` 调用。
 * 返回 JSON 字符串，失败时抛出 IllegalStateException（Rust 侧转换为 Err）。
 */
object HppetBridge {
    init {
        // NativeActivity 只是用 dlopen 拿到 android_main，JVM 不会注册这个库；
        // 这里显式加载一次，nativeSetForeground 等 JNI 方法才找得到实现。
        System.loadLibrary("hppet_android")
    }

    @Volatile private var controller: VpnController? = null
    @Volatile private var activity: Activity? = null

    /**
     * 前后台切换通知 Rust：后台时状态线程挂起，不查状态也不查节点。
     * 由 `dev.cpui.CpuiActivity` 的 onResume / onPause 调用。
     */
    @JvmStatic
    external fun nativeSetForeground(foreground: Boolean)

    @JvmStatic
    fun init(activity: Activity) {
        this.activity = activity
        if (controller == null) {
            synchronized(this) {
                if (controller == null) {
                    controller = VpnController(activity)
                }
            }
        }
    }

    @JvmStatic
    fun shutdown() {
        controller?.shutdown()
        controller = null
    }

    @JvmStatic
    fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        controller?.onActivityResult(requestCode, resultCode, data)
    }

    private fun requireController(): VpnController =
        controller ?: error("VPN 控制器尚未初始化")

    /**
     * 打开系统安装器安装下载好的 APK。
     * 没授予「安装未知应用」时先跳到系统设置，并返回 status=permission。
     */
    @JvmStatic
    fun installApk(path: String): String {
        val activity = activity ?: return """{"ok":false,"error":"应用尚未初始化"}"""
        val file = File(path)
        if (!file.isFile) {
            return """{"ok":false,"error":"更新包不存在"}"""
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
            !activity.packageManager.canRequestPackageInstalls()
        ) {
            activity.startActivity(
                Intent(
                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                    Uri.parse("package:${activity.packageName}"),
                ),
            )
            return """{"ok":false,"status":"permission","error":"需要允许安装未知应用"}"""
        }
        return try {
            val uri = FileProvider.getUriForFile(
                activity,
                "${activity.packageName}.fileprovider",
                file,
            )
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            activity.startActivity(intent)
            """{"ok":true,"status":"opened"}"""
        } catch (t: Throwable) {
            val message = t.message?.replace("\"", "'") ?: "打开安装器失败"
            """{"ok":false,"error":"$message"}"""
        }
    }

    @JvmStatic
    fun start(payloadJson: String): String = requireController().start(payloadJson)

    @JvmStatic
    fun stop(): String = requireController().stop()

    @JvmStatic
    fun status(): String = requireController().status()

    @JvmStatic
    fun info(): String = requireController().info()

    @JvmStatic
    fun setFollowAppExit(value: Boolean): String =
        requireController().setFollowAppExit(value)

    @JvmStatic
    fun serviceStatus(): String = requireController().serviceStatus()

    @JvmStatic
    fun installService(): String = requireController().installService()

    @JvmStatic
    fun uninstallService(): String = requireController().uninstallService()

    @JvmStatic
    fun restartService(): String = requireController().restartService()

    @JvmStatic
    fun restart(): String = requireController().restart()

    @JvmStatic
    fun exportScript(script: String, copy: Boolean): String =
        requireController().exportScript(script, copy)
}