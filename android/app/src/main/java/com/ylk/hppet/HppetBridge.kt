package com.ylk.hppet

import android.app.Activity
import android.app.DownloadManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.util.Log
import androidx.core.content.FileProvider
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest

/**
 * Rust JNI 入口：所有方法都由 `hppet_ui::platform::android::AndroidVpn` 调用。
 * 返回 JSON 字符串，失败时抛出 IllegalStateException（Rust 侧转换为 Err）。
 */
object HppetBridge {
    private const val TAG = "hppet"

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

    /** 服务组件安装/卸载后通知 Rust 刷新界面。 */
    external fun nativeServiceChanged()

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
        // 下载完成的广播注册在 Activity 上，不注销会连同 Activity 一起泄漏。
        downloadReceiver?.let { receiver ->
            runCatching { activity?.unregisterReceiver(receiver) }
        }
        downloadReceiver = null
        activity = null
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

    /** 系统下载管理器里正在等待安装的更新包。 */
    private data class PendingUpdate(val id: Long, val version: String, val sha256: String)

    @Volatile private var pendingUpdate: PendingUpdate? = null
    @Volatile private var downloadReceiver: BroadcastReceiver? = null

    /**
     * 交给系统下载管理器下载更新包；完成后校验 sha256 并打开系统安装器。
     * 系统下载在应用退到后台后仍会继续，进度显示在通知栏。
     */
    @JvmStatic
    fun downloadUpdate(url: String, sha256: String, version: String): String {
        val activity = activity ?: return """{"ok":false,"error":"应用尚未初始化"}"""
        val manager = activity.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager
        val name = "hppet-$version.apk"
        val dir = activity.getExternalFilesDir(null) ?: activity.filesDir
        val file = File(dir, name)
        if (file.exists()) file.delete()
        val request = DownloadManager.Request(Uri.parse(url))
            .setTitle("hppet $version")
            .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
            .setDestinationInExternalFilesDir(activity, null, name)
            .setAllowedOverMetered(true)
        val id = manager.enqueue(request)
        pendingUpdate = PendingUpdate(id, version, sha256)
        watchDownload(activity, id)
        return JSONObject().put("ok", true).put("id", id).toString()
    }

    private fun watchDownload(activity: Activity, id: Long) {
        if (downloadReceiver != null) return
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                if (intent.action != DownloadManager.ACTION_DOWNLOAD_COMPLETE) return
                if (intent.getLongExtra(DownloadManager.EXTRA_DOWNLOAD_ID, -1L) != id) return
                finishDownload(activity)
            }
        }
        val filter = IntentFilter(DownloadManager.ACTION_DOWNLOAD_COMPLETE)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            activity.registerReceiver(receiver, filter, Context.RECEIVER_EXPORTED)
        } else {
            activity.registerReceiver(receiver, filter)
        }
        downloadReceiver = receiver
    }

    private fun finishDownload(activity: Activity) {
        // 下载可能比页面活得久：Activity 已经销毁时不要拿它去启动安装器。
        if (activity.isFinishing || activity.isDestroyed) return
        val pending = pendingUpdate ?: return
        pendingUpdate = null
        val manager = activity.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager
        val status = manager.query(DownloadManager.Query().setFilterById(pending.id))?.use { cursor ->
            if (cursor.moveToFirst()) {
                cursor.getInt(cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS))
            } else {
                -1
            }
        } ?: -1
        if (status != DownloadManager.STATUS_SUCCESSFUL) {
            Log.w(TAG, "update download failed: status=$status")
            return
        }
        val dir = activity.getExternalFilesDir(null) ?: activity.filesDir
        val file = File(dir, "hppet-${pending.version}.apk")
        val digest = sha256Hex(file)
        if (pending.sha256.isNotEmpty() && digest != pending.sha256.lowercase()) {
            Log.w(TAG, "update sha256 mismatch: $digest")
            file.delete()
            return
        }
        installApk(file.absolutePath)
    }

    private fun sha256Hex(file: File): String = runCatching {
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val read = input.read(buffer)
                if (read <= 0) break
                digest.update(buffer, 0, read)
            }
        }
        digest.digest().joinToString("") { "%02x".format(it) }
    }.getOrDefault("")

    @JvmStatic
    fun start(payloadJson: String): String = try {
        requireController().start(payloadJson)
    } catch (t: Throwable) {
        // 避免 JNI 只看到 JavaException，把真实原因带回 Rust 提示。
        JSONObject()
            .put("ok", false)
            .put("error", t.message ?: t.toString())
            .toString()
    }

    @JvmStatic
    fun stop(): String = requireController().stop()

    @JvmStatic
    fun status(): String = controller?.status() ?: "{}"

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