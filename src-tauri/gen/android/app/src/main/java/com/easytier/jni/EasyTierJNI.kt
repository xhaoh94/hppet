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
     * path 为空时加载 APK 内置库；非空时加载应用目录里下载的 libeasytier_android_jni.so。
     * 同一个进程只能加载一个同名 native 库，切换版本后必须重启应用。
     */
    @Synchronized
    fun ensureLoaded(path: String?) {
        val requested = path?.trim()?.takeIf { it.isNotEmpty() }
        val current = loadedPath
        if (current != null) {
            if (requested != null && File(requested).absolutePath != current) {
                throw IllegalStateException("EasyTier 内核已加载，需重启应用才能切换")
            }
            return
        }

        if (requested != null) {
            val file = File(requested)
            if (!file.isFile || file.length() == 0L) {
                throw IllegalStateException("内核文件不存在：$requested")
            }
            // Android 14 起动态加载的代码文件需要是只读的
            runCatching { file.setReadOnly() }
            Log.i(TAG, "Loading EasyTier JNI: $requested")
            System.load(file.absolutePath)
            loadedPath = file.absolutePath
        } else {
            Log.i(TAG, "Loading built-in EasyTier JNI")
            System.loadLibrary("easytier_android_jni")
            loadedPath = "builtin"
        }
    }

    fun isLoaded(): Boolean = loadedPath != null

    fun loadedPath(): String? = loadedPath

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