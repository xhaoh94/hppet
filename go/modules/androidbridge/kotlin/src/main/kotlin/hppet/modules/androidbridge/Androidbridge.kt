package hppet.modules.androidbridge

import android.app.Activity
import android.app.DownloadManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.util.Log
import android.view.ViewConfiguration
import androidx.core.content.FileProvider
import com.ylk.hppet.VpnController
import dev.mygo.Native
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest

// Android 侧的原生模块实现：复用 0.2 的 VpnController / VpnBridgeClient 管理独立
// VPN 服务包，并补齐系统下载管理器、安装器与触摸设置入口。

fun makeBridge(): Bridge = GoAndroidBridge()

private object BridgeHost {
    private const val TAG = "hppet"

    @Volatile
    private var controller: VpnController? = null

    @Volatile
    private var downloadReceiver: BroadcastReceiver? = null

    @Volatile
    private var pendingUpdate: PendingUpdate? = null

    private data class PendingUpdate(val id: Long, val version: String, val sha256: String)

    fun ensureController(): VpnController {
        controller?.let { return it }
        synchronized(this) {
            controller?.let { return it }
            val a = Native.activity ?: error("应用尚未初始化")
            val created = Native.onMain { VpnController(a) }
            controller = created
            return created
        }
    }

    fun controllerOrNull(): VpnController? =
        controller ?: runCatching { ensureController() }.getOrNull()

    fun activity(): Activity = Native.activity ?: error("应用尚未初始化")

    fun downloadUpdate(url: String, sha256: String, version: String): String {
        val activity = activity()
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

    fun installApk(path: String): String {
        val activity = activity()
        val file = File(path)
        if (!file.isFile) {
            return JSONObject().put("ok", false).put("error", "更新包不存在").toString()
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
            return JSONObject()
                .put("ok", false)
                .put("status", "permission")
                .put("error", "需要允许安装未知应用")
                .toString()
        }
        return try {
            val uri = FileProvider.getUriForFile(
                activity,
                "${activity.packageName}.mygo.files",
                file,
            )
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            activity.startActivity(intent)
            JSONObject().put("ok", true).put("status", "opened").toString()
        } catch (t: Throwable) {
            JSONObject().put("ok", false).put("error", t.message ?: "打开安装器失败").toString()
        }
    }

    fun installApk(file: File) {
        try {
            installApk(file.absolutePath)
        } catch (t: Throwable) {
            Log.w(TAG, "open update installer failed", t)
        }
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
}

private class GoAndroidBridge : Bridge {
    private fun controller(): VpnController = BridgeHost.ensureController()

    private fun errorJson(t: Throwable): String {
        val root = generateSequence(t) { it.cause }.last()
        return JSONObject()
            .put("ok", false)
            .put("error", root.message ?: t.message ?: t.toString())
            .toString()
    }

    override fun start(payload: String): String = try {
        controller().start(payload)
    } catch (t: Throwable) {
        Log.w("hppet", "VPN start failed", t)
        errorJson(t)
    }

    override fun stop(): String = try {
        controller().stop()
    } catch (t: Throwable) {
        Log.w("hppet", "VPN stop failed", t)
        errorJson(t)
    }

    override fun status(): String = try {
        BridgeHost.controllerOrNull()?.status() ?: "{}"
    } catch (t: Throwable) {
        Log.w("hppet", "VPN status failed", t)
        "{}"
    }

    override fun info(): String = try {
        BridgeHost.controllerOrNull()?.info() ?: "{}"
    } catch (_: Throwable) {
        "{}"
    }

    override fun setFollowAppExit(value: Boolean): String = try {
        controller().setFollowAppExit(value)
    } catch (t: Throwable) {
        errorJson(t)
    }

    override fun serviceStatus(): String = try {
        controller().serviceStatus()
    } catch (t: Throwable) {
        Log.w("hppet", "VPN service status failed", t)
        JSONObject()
            .put("installed", false)
            .put("error", t.message ?: t.toString())
            .toString()
    }

    override fun installService(): String = try {
        controller().installService()
    } catch (t: Throwable) {
        errorJson(t)
    }

    override fun uninstallService(): String = try {
        controller().uninstallService()
    } catch (t: Throwable) {
        errorJson(t)
    }

    override fun restartService(): String = try {
        controller().restartService()
    } catch (t: Throwable) {
        errorJson(t)
    }

    override fun restart(): String = try {
        controller().restart()
    } catch (t: Throwable) {
        errorJson(t)
    }

    override fun exportScript(script: String, copy: Boolean): Boolean = try {
        controller().exportScript(script, copy) == "true"
    } catch (t: Throwable) {
        Log.w("hppet", "export script failed", t)
        false
    }

    override fun downloadUpdate(url: String, sha256: String, version: String): String = try {
        BridgeHost.downloadUpdate(url, sha256, version)
    } catch (t: Throwable) {
        errorJson(t)
    }

    override fun installApk(path: String): String = try {
        BridgeHost.installApk(path)
    } catch (t: Throwable) {
        errorJson(t)
    }

    override fun touchThresholds(): TouchThresholds {
        val context = Native.activity ?: Native.context
        val density = context.resources.displayMetrics.density.toDouble()
        return TouchThresholds(
            ViewConfiguration.getLongPressTimeout().toLong(),
            ViewConfiguration.get(context).scaledTouchSlop / density,
        )
    }

    override fun subscribeEvents(f: (String) -> Unit): AutoCloseable {
        val host: Activity = BridgeHost.activity()
        fun deliver(json: String) {
            runCatching { f(json) }.onFailure { Log.w("hppet", "deliver vpn event failed", it) }
        }
        // 1) 服务包广播事件。
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                if (intent.action != VpnEventHubProxy.ACTION_EVENT) return
                val json = intent.getStringExtra(VpnEventHubProxy.EXTRA_JSON) ?: return
                deliver(json)
            }
        }
        val filter = IntentFilter(VpnEventHubProxy.ACTION_EVENT)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            host.registerReceiver(receiver, filter, Context.RECEIVER_EXPORTED)
        } else {
            host.registerReceiver(receiver, filter)
        }
        // 2) 服务层控制信号：组件断开/重装。
        val controller = BridgeHost.controllerOrNull()
        controller?.setServiceControlListener { json -> deliver(json) }
        // 3) 系统网络切换（Wi-Fi/蜂窝切换、断网恢复）→ 通知 Go 刷新。
        val networkCallback = registerNetworkChanges(host) {
            deliver("""{"type":"network_changed"}""")
        }
        return AutoCloseable {
            runCatching { host.unregisterReceiver(receiver) }
            runCatching { controller?.setServiceControlListener(null) }
            networkCallback?.let { cb ->
                runCatching {
                    (host.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager)
                        ?.unregisterNetworkCallback(cb)
                }
            }
            Unit
        }
    }

    /** 监听默认网络变化；跳过 registerDefaultNetworkCallback 注册时的首次 onAvailable。 */
    private fun registerNetworkChanges(
        context: Context,
        onChange: () -> Unit,
    ): ConnectivityManager.NetworkCallback? {
        val manager = context.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            ?: return null
        val callback = object : ConnectivityManager.NetworkCallback() {
            private var first = true
            override fun onAvailable(network: Network) {
                if (first) {
                    first = false
                    return
                }
                runCatching { onChange() }
            }

            override fun onLost(network: Network) {
                runCatching { onChange() }
            }
        }
        return try {
            manager.registerDefaultNetworkCallback(callback)
            callback
        } catch (t: Throwable) {
            Log.w("hppet", "register network callback failed", t)
            null
        }
    }
}

/** 服务包事件广播常量与版本门控（避免主包直接依赖服务包内部类）。 */
private object VpnEventHubProxy {
    const val ACTION_EVENT = "com.ylk.hppet.vpn.action.EVENT"
    const val EXTRA_JSON = "json"
}
