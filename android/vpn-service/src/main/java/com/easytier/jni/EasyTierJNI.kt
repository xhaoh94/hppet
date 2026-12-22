package com.easytier.jni

import android.util.Log
import java.io.File

/** EasyTier Android JNI 接口。对应 libeasytier_android_jni.so。 */
object EasyTierJNI {
    private const val TAG = "EasyTierJNI"

    @Volatile
    private var loadedPath: String? = null

    /**
     * 在第一次调用任何 native 方法前加载内核。
     *
     * path 必须是应用目录里下载的 libeasytier_android_jni.so；不再使用 APK 内置库。
     * 同一个进程只能加载一个同名 native 库，切换版本后必须重启应用。
     */
    @Synchronized
    fun ensureLoaded(path: String?) {
        val requested = path?.trim()?.takeIf { it.isNotEmpty() }
            ?: throw IllegalStateException("尚未选择 EasyTier 内核，请先在设置中下载")
        val current = loadedPath
        if (current != null) {
            if (File(requested).absolutePath != current) {
                throw IllegalStateException("EasyTier 内核已加载，需重启应用才能切换")
            }
            return
        }

        val file = File(requested)
        if (!file.isFile || file.length() == 0L) {
            throw IllegalStateException("内核文件不存在：$requested")
        }
        // Android 14 起动态加载的代码文件需要是只读的
        runCatching { file.setReadOnly() }
        Log.i(TAG, "Loading EasyTier JNI: $requested")
        System.load(file.absolutePath)
        loadedPath = file.absolutePath
    }

    fun isLoaded(): Boolean = loadedPath != null

    fun loadedPath(): String? = loadedPath

    /** EasyTier 原生实例事件（代理网段、DHCP 地址、节点变化），可选能力。 */
    interface InstanceEventCallback {
        fun onEvent(eventInstanceName: String, event: String)

        /**
         * 带事件载荷的重载（payloadJson 为 GlobalCtxEvent 的 JSON，如
         * {"PeerConnAdded":{...}}）。新内核优先走这个签名；旧内核只会调用
         * 两参版本，新服务包同时实现两者。
         */
        fun onEvent(eventInstanceName: String, event: String, payloadJson: String) {
            onEvent(eventInstanceName, event)
        }
    }

    /**
     * 注册实例事件回调。旧内核没有该符号时会抛 UnsatisfiedLinkError，
     * 调用方应捕获并回退到轮询。
     */
    @JvmStatic
    external fun setInstanceEventCallback(callback: InstanceEventCallback?): Int

    /** 订阅指定实例的原生事件；旧内核同样会抛 UnsatisfiedLinkError。 */
    @JvmStatic
    external fun subscribeInstanceEvents(instanceName: String): Int

    @JvmStatic external fun setTunFd(instanceName: String, fd: Int): Int

    @JvmStatic external fun parseConfig(config: String): Int

    @JvmStatic external fun runNetworkInstance(config: String): Int

    @JvmStatic external fun retainNetworkInstance(instanceNames: Array<String>?): Int

    @JvmStatic external fun deleteNetworkInstance(instanceName: String): Int

    @JvmStatic external fun collectNetworkInfos(maxLength: Int): String?

    @JvmStatic external fun listInstances(maxLength: Int): String?

    @JvmStatic external fun getLastError(): String?

    @JvmStatic
    fun stopAllInstances(): Int = retainNetworkInstance(null)

    /** 2.6.x JNI 没有 deleteNetworkInstance，失败时退回停止全部实例。 */
    fun stopInstance(instanceName: String) {
        if (!isLoaded()) return
        val result = runCatching { deleteNetworkInstance(instanceName) }
        if (result.isFailure) {
            runCatching { stopAllInstances() }
        }
    }
}