package com.ylk.hppet.vpn

import android.app.Activity
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.PackageManager
import android.content.pm.Signature
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.Process
import android.util.Log
import androidx.core.content.FileProvider
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

@InvokeArg
class StartVpnArgs {
    lateinit var instanceName: String
    lateinit var config: String
    var ipv4: String? = null
    var ipv6: String? = null
    var routes: Array<String> = arrayOf()
    var dns: Array<String> = arrayOf()
    var mtu: Int = 1300
    var title: String = "hppet"
    var text: String = "组网运行中"
    var waitForIpMs: Long = 10000
    var kernelPath: String? = null
    var kernelVersion: String? = null
    var followAppExit: Boolean = false
}

@InvokeArg
class FollowAppExitArgs {
    var value: Boolean = false
}

/**
 * Tauri 侧客户端：真正的 EasyTier 实例、TUN、内核和通知都在独立服务包
 * com.ylk.hppet.vpn 里。主 App 只负责 UI、安装/授权引导和透传参数。
 *
 * 服务包没有最近任务卡片，Flyme 划掉主 App 不会连带杀掉 VPN。
 *
 * 注意：Tauri 的 Android 插件命令默认在主线程执行，而 bindService 的
 * onServiceConnected 也回调到主线程。如果这里同步等待服务连接，就会主线程
 * 自己等自己，表现为装完服务组件后整个界面卡死。所有可能阻塞的服务调用
 * 都放到单个后台线程执行。
 */
@TauriPlugin
class VpnPlugin(private val activity: Activity) : Plugin(activity) {
    companion object {
        private const val TAG = "hppet-vpn-plugin"
        private const val SERVICE_PACKAGE = "com.ylk.hppet.vpn"
        private const val SERVICE_CLASS = "com.ylk.hppet.vpn.VpnBridgeService"
        private const val PERMISSION_ACTIVITY = "com.ylk.hppet.vpn.VpnPermissionActivity"
        private const val SERVICE_ASSET = "vpn-service.apk"
    }

    @Volatile
    private var service: IVpnService? = null

    @Volatile
    private var bound = false

    @Volatile
    private var serviceLatch = CountDownLatch(1)

    private val worker = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "hppet-vpn-client").apply { isDaemon = true }
    }

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, binder: IBinder?) {
            service = binder?.let { IVpnService.Stub.asInterface(it) }
            serviceLatch.countDown()
            Log.d(TAG, "vpn service connected")
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            service = null
            bound = false
            serviceLatch = CountDownLatch(1)
            Log.w(TAG, "vpn service disconnected")
        }
    }

    init {
        bindService()
    }

    private fun isInstalled(): Boolean = runCatching {
        activity.packageManager.getPackageInfo(SERVICE_PACKAGE, 0)
        true
    }.getOrDefault(false)

    private fun installedVersion(): String = runCatching {
        activity.packageManager.getPackageInfo(SERVICE_PACKAGE, 0).versionName.orEmpty()
    }.getOrDefault("")

    private fun signaturesOf(packageName: String): List<Signature> = runCatching {
        val pm = activity.packageManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            pm.getPackageInfo(packageName, PackageManager.GET_SIGNING_CERTIFICATES)
                .signingInfo?.apkContentsSigners?.toList().orEmpty()
        } else {
            @Suppress("DEPRECATION")
            pm.getPackageInfo(packageName, PackageManager.GET_SIGNATURES)
                .signatures?.toList().orEmpty()
        }
    }.getOrDefault(emptyList())

    /** 服务包必须和主应用同签名，否则 BIND_VPN_BRIDGE 权限会拒绝绑定。 */
    private fun serviceSignatureMatches(): Boolean {
        val main = signaturesOf(activity.packageName)
        val service = signaturesOf(SERVICE_PACKAGE)
        if (main.isEmpty() || service.isEmpty()) return true
        return main.size == service.size && main.all { a ->
            service.any { b -> a.toByteArray().contentEquals(b.toByteArray()) }
        }
    }

    @Synchronized
    private fun bindService() {
        if (bound) return
        if (!isInstalled()) return
        try {
            serviceLatch = CountDownLatch(1)
            val intent = Intent().setComponent(ComponentName(SERVICE_PACKAGE, SERVICE_CLASS))
            bound = activity.applicationContext.bindService(
                intent,
                connection,
                Context.BIND_AUTO_CREATE,
            )
            Log.d(TAG, "bind vpn service -> $bound")
        } catch (t: Throwable) {
            Log.w(TAG, "bind vpn service failed: ${t.message}")
        }
    }

    @Synchronized
    private fun resetBinding() {
        if (bound) {
            runCatching { activity.applicationContext.unbindService(connection) }
        }
        bound = false
        service = null
        serviceLatch = CountDownLatch(1)
    }

    @Synchronized
    private fun withService(timeoutMs: Long = 4_000): IVpnService? {
        service?.let { return it }
        if (!isInstalled()) return null
        bindService()
        val connected = try {
            serviceLatch.await(timeoutMs, TimeUnit.MILLISECONDS)
        } catch (_: InterruptedException) {
            false
        }
        if (!connected) {
            // 服务包刚重装、签名不匹配或进程启动失败时，旧的 binding 可能永远
            // 等不到 onServiceConnected。释放后让下一次调用重新绑定，避免卡死。
            Log.w(TAG, "bind vpn service timeout, reset binding")
            resetBinding()
        }
        return if (connected) service else null
    }

    private fun resolveOnUi(invoke: Invoke, result: JSObject) {
        activity.runOnUiThread { invoke.resolve(result) }
    }

    private fun rejectOnUi(invoke: Invoke, message: String) {
        activity.runOnUiThread { invoke.reject(message) }
    }

    private fun runAsync(invoke: Invoke, block: () -> Unit) {
        worker.execute {
            try {
                block()
            } catch (t: Throwable) {
                rejectOnUi(invoke, t.message ?: "VPN 操作失败")
            }
        }
    }

    private fun requireService(timeoutMs: Long = 8_000): IVpnService {
        if (!isInstalled()) {
            throw IllegalStateException("VPN 服务组件未安装，请先在设置中安装服务组件")
        }
        if (!serviceSignatureMatches()) {
            throw IllegalStateException("VPN 服务组件签名与当前应用不一致，请在设置中卸载后重新安装")
        }
        return withService(timeoutMs)
            ?: throw IllegalStateException("VPN 服务组件未连接，请稍后重试")
    }

    @Command
    fun start(invoke: Invoke) {
        val args = try {
            invoke.parseArgs(StartVpnArgs::class.java)
        } catch (t: Throwable) {
            invoke.reject("读取连接参数失败：${t.message}")
            return
        }

        runAsync(invoke) {
            val binder = requireService()

            val payload = JSONObject().apply {
                put("instanceName", args.instanceName)
                put("config", args.config)
                put("ipv4", args.ipv4)
                put("ipv6", args.ipv6)
                put("routes", JSONArray(args.routes.toList()))
                put("dns", JSONArray(args.dns.toList()))
                put("mtu", args.mtu)
                put("title", args.title)
                put("text", args.text)
                put("waitForIpMs", args.waitForIpMs)
                put("kernelPath", args.kernelPath)
            }

            val kernelPath = args.kernelPath
            if (kernelPath.isNullOrBlank() || !File(kernelPath).isFile) {
                throw IllegalStateException("请先在设置中下载并选择 Android 内核")
            }
            val installedKernel = try {
                ParcelFileDescriptor.open(
                    File(kernelPath),
                    ParcelFileDescriptor.MODE_READ_ONLY,
                ).use { fd ->
                    binder.installKernel(fd, args.kernelVersion ?: "selected")
                }
            } catch (t: Throwable) {
                throw IllegalStateException("把内核传递给 VPN 服务组件失败：${t.message}", t)
            }
            if (installedKernel.isBlank()) {
                throw IllegalStateException("VPN 服务组件没有返回内核路径")
            }
            payload.put("kernelPath", installedKernel)

            val raw = binder.start(payload.toString(), args.followAppExit)
            val response = JSONObject(raw)
            if (response.optBoolean("needPermission")) {
                startPermissionActivity()
                if (!waitUntilRunning(binder, 25_000)) {
                    throw IllegalStateException("VPN 授权未完成或连接超时")
                }
            } else if (!response.optBoolean("ok")) {
                throw IllegalStateException(response.optString("error", "安卓 VPN 启动失败"))
            }

            val result = JSObject()
            result.put("ok", true)
            result.put("ipv4", response.optString("ipv4", ""))
            resolveOnUi(invoke, result)
        }
    }

    private fun startPermissionActivity() {
        val intent = Intent().setComponent(
            ComponentName(SERVICE_PACKAGE, PERMISSION_ACTIVITY),
        )
        activity.runOnUiThread {
            runCatching { activity.startActivity(intent) }
        }
    }

    private fun waitUntilRunning(binder: IVpnService, timeoutMs: Long): Boolean {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            val running = runCatching {
                JSONObject(binder.status()).optBoolean("running", false)
            }.getOrDefault(false)
            if (running) return true
            try {
                Thread.sleep(250)
            } catch (_: InterruptedException) {
                return false
            }
        }
        return false
    }

    @Command
    fun stop(invoke: Invoke) {
        runAsync(invoke) {
            withService(2_000)?.stop()
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    @Command
    fun status(invoke: Invoke) {
        runAsync(invoke) {
            val result = JSObject()
            result.put("installed", isInstalled())
            try {
                val binder = withService(1_500)
                val raw = binder?.status()
                val json = if (raw.isNullOrBlank()) JSONObject() else JSONObject(raw)
                result.put("running", json.optBoolean("running", false))
                result.put("error", json.optString("error", ""))
            } catch (t: Throwable) {
                result.put("running", false)
                result.put("error", t.message ?: "")
            }
            resolveOnUi(invoke, result)
        }
    }

    @Command
    fun info(invoke: Invoke) {
        runAsync(invoke) {
            val raw = withService(2_000)?.networkInfo() ?: "{}"
            resolveOnUi(invoke, JSObject().put("info", raw))
        }
    }

    @Command
    fun setFollowAppExit(invoke: Invoke) {
        val args = try {
            invoke.parseArgs(FollowAppExitArgs::class.java)
        } catch (t: Throwable) {
            invoke.reject("读取服务设置失败：${t.message}")
            return
        }
        runAsync(invoke) {
            withService(2_000)?.setFollowAppExit(args.value)
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    @Command
    fun installService(invoke: Invoke) {
        runAsync(invoke) {
            if (isInstalled() && !serviceSignatureMatches()) {
                val intent = Intent(
                    Intent.ACTION_DELETE,
                    Uri.parse("package:$SERVICE_PACKAGE"),
                )
                activity.runOnUiThread { activity.startActivity(intent) }
                rejectOnUi(
                    invoke,
                    "服务组件签名与当前应用不一致，已打开卸载界面；卸载后再重新安装",
                )
                return@runAsync
            }

            val output = File(activity.cacheDir, SERVICE_ASSET)
            activity.assets.open(SERVICE_ASSET).use { input ->
                output.outputStream().use { input.copyTo(it) }
            }
            val uri = FileProvider.getUriForFile(
                activity,
                "${activity.packageName}.fileprovider",
                output,
            )
            val intent = Intent(Intent.ACTION_VIEW)
                .setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            activity.runOnUiThread {
                activity.startActivity(intent)
            }
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    @Command
    fun uninstallService(invoke: Invoke) {
        try {
            if (!isInstalled()) {
                invoke.resolve(JSObject().put("ok", true))
                return
            }
            val intent = Intent(
                Intent.ACTION_DELETE,
                Uri.parse("package:$SERVICE_PACKAGE"),
            )
            activity.startActivity(intent)
            invoke.resolve(JSObject().put("ok", true))
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "打开卸载界面失败")
        }
    }

    @Command
    fun serviceStatus(invoke: Invoke) {
        runAsync(invoke) {
            val result = JSObject()
            val installed = isInstalled()
            result.put("installed", installed)
            result.put("version", installedVersion())
            var running = false
            var error = ""
            if (installed) {
                runCatching {
                    val binder = withService(1_500)
                    val raw = binder?.status()
                    val json = if (raw.isNullOrBlank()) JSONObject() else JSONObject(raw)
                    running = json.optBoolean("running", false)
                    error = json.optString("error", "")
                }.onFailure { error = it.message ?: "" }
            }
            result.put("running", running)
            result.put("error", error)
            resolveOnUi(invoke, result)
        }
    }

    @Command
    fun restartService(invoke: Invoke) {
        runAsync(invoke) {
            runCatching { withService(2_000)?.shutdown() }
            service = null
            bound = false
            serviceLatch = CountDownLatch(1)
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    @Command
    fun restart(invoke: Invoke) {
        runAsync(invoke) {
            runCatching { withService(2_000)?.stop() }
            resolveOnUi(invoke, JSObject().put("ok", true))
            Handler(Looper.getMainLooper()).postDelayed({
                runCatching { activity.finishAffinity() }
                Process.killProcess(Process.myPid())
            }, 350)
        }
    }
}