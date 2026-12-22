package com.ylk.hppet.vpn

import android.app.Service
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.Process
import android.os.ResultReceiver
import android.util.Log
import org.json.JSONObject
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * 主 App 与服务包之间的 Binder 桥。
 *
 * 服务包没有最近任务卡片，主 App 被 Flyme 强制停止时不会连带杀掉这里。
 * 主 App 进程死亡会触发 onUnbind，由 followAppExit 决定是否停止 VPN。
 */
class VpnBridgeService : Service() {

    companion object {
        private const val TAG = "hppet-vpn"
        private const val MAIN_APP_PACKAGE = "com.ylk.hppet"
        const val ACTION_START_PENDING = "com.ylk.hppet.vpn.action.START_PENDING"

        @Volatile
        var instance: VpnBridgeService? = null
            private set

        @Volatile
        var pendingStart: PendingStart? = null
            private set

        fun clearPending() {
            pendingStart = null
        }
    }

    data class PendingStart(val argsJson: String, val followAppExit: Boolean)

    @Volatile
    private var followAppExit = false

    private val binder = object : IVpnService.Stub() {
        override fun start(argsJson: String, followAppExit: Boolean): String {
            this@VpnBridgeService.vpnStartBlockReason()?.let {
                clearPending()
                return errorJson(it)
            }
            this@VpnBridgeService.followAppExit = followAppExit
            if (VpnService.prepare(this@VpnBridgeService) != null) {
                pendingStart = PendingStart(argsJson, followAppExit)
                return needPermissionJson()
            }
            return startNow(argsJson, followAppExit)
        }

        override fun stop() {
            EasyTierVpnService.instance?.stopVpn(deleteInstance = true)
        }

        override fun status(): String =
            EasyTierVpnService.instance?.statusJson() ?: offlineJson()

        override fun networkInfo(): String =
            EasyTierVpnService.instance?.networkInfoJson() ?: "{}"

        override fun setFollowAppExit(followAppExit: Boolean) {
            this@VpnBridgeService.followAppExit = followAppExit
            EasyTierVpnService.instance?.setFollowAppExit(followAppExit)
            Log.i(TAG, "setFollowAppExit=$followAppExit")
        }

        // 兼容已安装测试主包的 Binder 调用。恢复由会话管理，旧开关不再改变行为。
        override fun setAutoRecover(enabled: Boolean) = Unit

        override fun setEventCallback(cb: IVpnEventCallback?) {
            VpnEventHub.setCallback(cb)
            Log.i(TAG, "event callback ${if (cb != null) "registered" else "cleared"}")
        }

        override fun installKernel(fd: ParcelFileDescriptor, version: String): String {
            val safeVersion = version.trim()
                .replace(Regex("[^A-Za-z0-9._-]"), "_")
                .ifBlank { "selected" }
            val abi = Build.SUPPORTED_ABIS.firstOrNull() ?: "arm64-v8a"
            val dir = File(filesDir, "kernels/$safeVersion/$abi").apply { mkdirs() }
            val output = File(dir, "libeasytier_android_jni.so")
            // 同版本号也可能是不同的构建：先落盘算哈希，内容相同才复用，
            // 只看文件名和大小会一直加载过期内核。
            val temp = File(dir, "kernel.tmp")
            ParcelFileDescriptor.AutoCloseInputStream(fd).use { input ->
                temp.outputStream().use { input.copyTo(it) }
            }
            val incoming = temp.sha256()
            if (output.isFile && output.length() == temp.length() && output.sha256() == incoming) {
                temp.delete()
                return output.absolutePath
            }
            if (output.exists()) output.delete()
            if (!temp.renameTo(output)) {
                temp.copyTo(output, overwrite = true)
                temp.delete()
            }
            Log.i(TAG, "kernel installed: ${output.absolutePath} (${output.length()} bytes)")
            return output.absolutePath
        }

        override fun shutdown() {
            Log.i(TAG, "shutdown requested")
            runCatching { EasyTierVpnService.instance?.stopVpn(deleteInstance = true) }
            stopSelf()
            Handler(Looper.getMainLooper()).postDelayed({
                Process.killProcess(Process.myPid())
            }, 300)
        }
    }

    override fun onCreate() {
        super.onCreate()
        instance = this
        Log.i(TAG, "bridge created")
    }

    override fun onBind(intent: Intent?): IBinder = binder

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_START_PENDING) {
            Thread {
                runCatching { startPending() }
                    .onFailure { Log.e(TAG, "start pending failed", it) }
            }.apply { isDaemon = true }.start()
        }
        return START_NOT_STICKY
    }

    /**
     * 主 App 进程死亡/被 Flyme 强杀时系统会解绑；只有勾选了跟随退出才停 VPN。
     */
    override fun onUnbind(intent: Intent?): Boolean {
        Log.i(TAG, "bridge onUnbind")
        val vpn = EasyTierVpnService.instance
        if (!mainAppInstalled()) {
            Log.i(TAG, "main app uninstalled, stopping vpn")
            vpn?.stopVpn(deleteInstance = true)
            notifyMainAppUninstalled()
            return super.onUnbind(intent)
        }
        if (vpn != null && followAppExit && vpn.hasSession()) {
            Log.i(TAG, "main app gone and followAppExit=true, stopping vpn")
            vpn.stopVpn(deleteInstance = true)
        } else {
            Log.i(TAG, "main app gone but vpn remains")
        }
        return super.onUnbind(intent)
    }

    override fun onDestroy() {
        Log.i(TAG, "bridge onDestroy")
        instance = null
        super.onDestroy()
    }

    private fun notifyMainAppUninstalled() {
        UninstallNotifications.show(this)
    }

    private fun mainAppInstalled(): Boolean = runCatching {
        packageManager.getPackageInfo(MAIN_APP_PACKAGE, 0)
        true
    }.getOrDefault(false)

    private fun startPending() {
        val pending = pendingStart ?: return
        pendingStart = null
        Log.i(TAG, "starting pending vpn after permission")
        startNow(pending.argsJson, pending.followAppExit)
    }

    private fun startNow(argsJson: String, followAppExit: Boolean): String {
        this.followAppExit = followAppExit
        val vpn = try {
            awaitVpnService()
        } catch (e: Exception) {
            Log.e(TAG, "startForegroundService failed", e)
            return errorJson("系统拒绝启动 VPN 前台服务：" + e.javaClass.simpleName)
        } ?: return errorJson("VPN 前台服务启动超时")
        return vpn.startFromBinder(argsJson, followAppExit)
    }

    private fun awaitVpnService(): EasyTierVpnService? {
        EasyTierVpnService.instance?.let { return it }
        // 等到 onStartCommand 真正进入前台；只等 onCreate 的 instance 会抢跑。
        val ready = CountDownLatch(1)
        val callback = object : ResultReceiver(null) {
            override fun onReceiveResult(resultCode: Int, resultData: Bundle?) {
                ready.countDown()
            }
        }
        startForegroundService(Intent(this, EasyTierVpnService::class.java)
            .setAction(EasyTierVpnService.ACTION_PREPARE)
            .putExtra(EasyTierVpnService.EXTRA_READY, callback))
        return if (ready.await(3, TimeUnit.SECONDS)) EasyTierVpnService.instance else null
    }

    private fun needPermissionJson(): String = JSONObject().apply {
        put("ok", false)
        put("needPermission", true)
        put("error", "需要 VPN 授权")
    }.toString()

    private fun offlineJson(): String = JSONObject().apply {
        put("running", false)
        put("error", "")
        put("instanceName", "")
        put("ipv4", "")
        put("followAppExit", false)
    }.toString()

    private fun errorJson(message: String): String = JSONObject().apply {
        put("ok", false)
        put("error", message)
        put("ipv4", message)
    }.toString()
}

/** 计算文件内容的 SHA-256，用于判断内核文件是否真的换了。 */
private fun File.sha256(): String {
    val digest = java.security.MessageDigest.getInstance("SHA-256")
    inputStream().use { input ->
        val buffer = ByteArray(64 * 1024)
        while (true) {
            val read = input.read(buffer)
            if (read <= 0) break
            digest.update(buffer, 0, read)
        }
    }
    return digest.digest().joinToString("") { "%02x".format(it) }
}
