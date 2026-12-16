package com.ylk.hppet

import android.app.Activity
import android.content.Intent

/**
 * Rust JNI 入口：所有方法都由 `hppet_ui::platform::android::AndroidVpn` 调用。
 * 返回 JSON 字符串，失败时抛出 IllegalStateException（Rust 侧转换为 Err）。
 */
object HppetBridge {
    @Volatile private var controller: VpnController? = null

    /**
     * 前后台切换通知 Rust：后台时状态线程挂起，不查状态也不查节点。
     * 由 `dev.cpui.CpuiActivity` 的 onResume / onPause 调用。
     */
    @JvmStatic
    external fun nativeSetForeground(foreground: Boolean)

    @JvmStatic
    fun init(activity: Activity) {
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