package com.ylk.hppet.vpn

import android.app.Service
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.Process
import android.util.Log
import org.json.JSONObject
import java.io.File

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

        override fun installKernel(fd: ParcelFileDescriptor, version: String): String {
            val safeVersion = version.trim()
                .replace(Regex("[^A-Za-z0-9._-]"), "_")
                .ifBlank { "selected" }
            val abi = Build.SUPPORTED_ABIS.firstOrNull() ?: "arm64-v8a"
            val dir = File(filesDir, "kernels/$safeVersion/$abi").apply { mkdirs() }
            val output = File(dir, "libeasytier_android_jni.so")
            // 上次安装时 setReadOnly 会去掉写权限，重装同版本前先删除旧的。
            if (output.exists()) output.delete()
            ParcelFileDescriptor.AutoCloseInputStream(fd).use { input ->
                output.outputStream().use { input.copyTo(it) }
            }
            runCatching { output.setReadOnly() }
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
        if (vpn != null && followAppExit && vpn.isRunning()) {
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
        packageManager.getPackageInfo("com.ylk.hppet", 0)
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
        val vpn = awaitVpnService(create = true)
            ?: return errorJson("VPN 服务未启动")
        return vpn.startFromBinder(argsJson, followAppExit)
    }

    private fun awaitVpnService(create: Boolean): EasyTierVpnService? {
        EasyTierVpnService.instance?.let { return it }
        if (create) {
            runCatching {
                val intent = Intent(this, EasyTierVpnService::class.java)
                    .setAction(EasyTierVpnService.ACTION_PREPARE)
                startForegroundService(intent)
            }.onFailure { Log.w(TAG, "create vpn service failed: ${it.message}") }
        }
        val deadline = System.currentTimeMillis() + 3_000
        while (System.currentTimeMillis() < deadline) {
            EasyTierVpnService.instance?.let { return it }
            try {
                Thread.sleep(20)
            } catch (_: InterruptedException) {
                return null
            }
        }
        return EasyTierVpnService.instance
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