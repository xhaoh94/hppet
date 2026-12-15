package com.ylk.hppet.vpn

import android.app.Activity
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.Uri
import android.os.Bundle
import android.os.DeadObjectException
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.PersistableBundle
import android.os.Process
import android.util.Log
import android.webkit.WebView
import androidx.activity.result.ActivityResult
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import app.tauri.annotation.ActivityCallback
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
class ExportScriptArgs {
    lateinit var script: String
    var copy: Boolean = false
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
        private const val TAG = VpnBridgeClient.TAG
        private const val SERVICE_PACKAGE = VpnBridgeClient.PACKAGE
        private const val SERVICE_ASSET = "vpn-service.apk"
    }

    private val bridge = VpnBridgeClient(activity.applicationContext)
    private val worker = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "hppet-vpn-client").apply { isDaemon = true }
    }
    // 空闲服务包可能已被系统冻结。继续同步查询会触发 Android 的
    // “Sync transaction while frozen” 杀进程。接管时读一次，启动成功再恢复读取。
    private var checkRunning = true
    private var recovering = false
    private fun readStatus(): JSONObject? {
        if (!checkRunning) return null
        val remote = bridge.current() ?: return null
        val status = JSONObject(remote.status())
        recovering = status.optString("recovery").isNotEmpty()
        checkRunning = status.optBoolean("running") || recovering
        return status
    }

    private val ui = Handler(Looper.getMainLooper())
    private var pendingConnect: Invoke? = null
    private val connectTimeout = Runnable {
        pendingConnect?.reject("系统未返回 VPN 授权结果，请检查是否允许 hppet 打开服务组件")
        pendingConnect = null
    }
    private var webView: WebView? = null
    private val stateChanges = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val failed = intent.getBooleanExtra("recoveryFailed", false)
            webView?.evaluateJavascript("window.dispatchEvent(new CustomEvent('hppet-vpn-state',{detail:$failed}))", null)
        }
    }
    private val packages = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.data?.schemeSpecificPart != SERVICE_PACKAGE) return
            if (intent.action == Intent.ACTION_PACKAGE_REMOVED) {
                bridge.release("VPN 服务组件正在更新或已卸载")
                if (intent.getBooleanExtra(Intent.EXTRA_REPLACING, false)) return
            }
            webView?.evaluateJavascript("window.dispatchEvent(new Event('hppet-vpn-package'))", null)
        }
    }

    init {
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_PACKAGE_ADDED)
            addAction(Intent.ACTION_PACKAGE_REMOVED)
            addAction(Intent.ACTION_PACKAGE_CHANGED)
            addAction(Intent.ACTION_PACKAGE_REPLACED)
            addDataScheme("package")
        }
        ContextCompat.registerReceiver(activity, packages, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
        ContextCompat.registerReceiver(activity, stateChanges,
            IntentFilter("com.ylk.hppet.vpn.action.STATE_CHANGED"),
            "com.ylk.hppet.vpn.permission.BIND_VPN_BRIDGE", null, ContextCompat.RECEIVER_EXPORTED)
        worker.execute {
            runCatching { bridge.restore() }.onFailure { Log.w(TAG, "restore VPN bridge failed", it) }
        }
    }

    override fun load(webView: WebView) {
        this.webView = webView
    }

    override fun onDestroy(activity: AppCompatActivity) {
        activity.unregisterReceiver(packages)
        activity.unregisterReceiver(stateChanges)
        webView = null
        ui.removeCallbacks(connectTimeout)
        pendingConnect?.reject("应用已关闭，已取消 VPN 连接")
        pendingConnect = null
        bridge.release()
        worker.shutdownNow()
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
            } catch (e: DeadObjectException) {
                bridge.release()
                rejectOnUi(invoke, "VPN 服务组件进程已退出，请重新连接")
            } catch (t: Throwable) {
                Log.w(TAG, invoke.command + " failed", t)
                rejectOnUi(invoke, t.message ?: "VPN 操作失败：" + t.javaClass.simpleName)
            }
        }
    }

    @Command
    fun start(invoke: Invoke) {
        runAsync(invoke) {
            // 旧版服务组件也可能直接 prepare，进入任一连接协议前先拦截。
            activity.vpnStartBlockReason()?.let {
                rejectOnUi(invoke, it)
                return@runAsync
            }
            val args = invoke.parseArgs(StartVpnArgs::class.java)
            check(args.kernelPath?.let { File(it).isFile } == true) { "请先在设置中下载并选择 Android 内核" }
            bridge.validate(bridge.installed())
            if (!bridge.supportsForegroundConnect()) {
                // 已安装的旧组件不支持前台交接，保留原协议直到用户手动重装。
                val binder = try {
                    checkNotNull(bridge.bind())
                } catch (e: Exception) {
                    throw IllegalStateException("旧版 VPN 服务组件绑定失败，请在设置中重装服务组件：" + e.message, e)
                }
                startVpn(invoke, args, binder, legacy = true)
                return@runAsync
            }
            activity.runOnUiThread {
                if (pendingConnect != null) {
                    invoke.reject("正在请求 VPN 授权")
                    return@runOnUiThread
                }
                val intent = Intent("com.ylk.hppet.vpn.action.CONNECT").setComponent(VpnBridgeClient.CONNECT)
                if (bridge.current() == null) {
                    intent.putExtras(Bundle().apply { putBinder("client", bridge.clientToken) })
                }
                pendingConnect = invoke
                try {
                    startActivityForResult(invoke, intent, "onVpnPrepared")
                    ui.postDelayed(connectTimeout, 120_000)
                } catch (e: Exception) {
                    pendingConnect = null
                    Log.w(TAG, "start VPN activity failed", e)
                    invoke.reject("无法打开 VPN 服务组件，请检查系统关联启动权限：" + e.javaClass.simpleName)
                }
            }
        }
    }

    @ActivityCallback
    fun onVpnPrepared(invoke: Invoke, result: ActivityResult) {
        if (pendingConnect !== invoke) return
        ui.removeCallbacks(connectTimeout)
        pendingConnect = null
        if (result.resultCode != Activity.RESULT_OK) {
            invoke.reject(result.data?.getStringExtra("error") ?: "系统未完成 VPN 授权，请检查关联启动权限")
            return
        }
        runAsync(invoke) {
            bridge.validate(bridge.installed())
            result.data?.extras?.getBinder("bridge")?.let { bridge.acceptForeground(it) }
            val binder = checkNotNull(bridge.current()) { "VPN 服务组件在授权期间已断开，请重新连接" }
            startVpn(invoke, invoke.parseArgs(StartVpnArgs::class.java), binder, legacy = false)
        }
    }

    private fun startVpn(invoke: Invoke, args: StartVpnArgs, binder: IVpnService, legacy: Boolean) {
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
            // 兼容已安装的早期测试组件；新版组件在建立 TUN 后自行启用恢复。
            put("autoRecover", true)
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

        // 授权、绑定和内核传输期间，其他应用也可能刚刚建立 VPN。
        activity.vpnStartBlockReason()?.let {
            rejectOnUi(invoke, it)
            return
        }
        val raw = binder.start(payload.toString(), args.followAppExit)
        val response = JSONObject(raw)
        if (response.optBoolean("needPermission")) {
            check(legacy) { "系统 VPN 授权已失效，请重新连接" }
            startPermissionActivity()
            if (!waitUntilRunning(binder, 25_000)) {
                throw IllegalStateException("VPN 授权未完成或连接超时")
            }
        } else if (!response.optBoolean("ok")) {
            throw IllegalStateException(response.optString("error", "安卓 VPN 启动失败"))
        }

        recovering = false
        checkRunning = true
        val result = JSObject()
        result.put("ok", true)
        result.put("ipv4", response.optString("ipv4", ""))
        resolveOnUi(invoke, result)
    }

    private fun startPermissionActivity() {
        val intent = Intent().setComponent(
            ComponentName(SERVICE_PACKAGE, "$SERVICE_PACKAGE.VpnPermissionActivity"),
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
            val remote = checkNotNull(bridge.current()) { "VPN 服务组件已断开，无法确认停止结果" }
            // 切换配置是 stop 后立即 start。关闭 TUN 后系统仍会短暂报告旧网络，
            // 在工作线程等该网络的 onLost；无论是否收到，下一次启动仍须重新检查。
            // 取消等待时系统 VPN 属于其他应用，不应等待它断开。
            val release = runCatching { if (recovering) null else watchVpnRelease() }
                .onFailure { Log.w(TAG, "Cannot watch VPN release", it) }.getOrNull()
            try {
                remote.stop()
                checkRunning = false
                recovering = false
                release?.await()
            } finally {
                release?.close()
            }
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    private fun watchVpnRelease(): VpnRelease? {
        val manager = activity.getSystemService(ConnectivityManager::class.java) ?: return null
        val network = manager.vpnNetwork() ?: return null
        return VpnRelease(manager, network).also { manager.registerNetworkCallback(vpnNetworkRequest(), it) }
    }

    private class VpnRelease(
        private val manager: ConnectivityManager,
        private val network: Network,
    ) : ConnectivityManager.NetworkCallback() {
        private val lost = CountDownLatch(1)

        override fun onLost(network: Network) {
            if (network == this.network) lost.countDown()
        }

        fun await() {
            if (manager.getNetworkCapabilities(network) != null) lost.await(1, TimeUnit.SECONDS)
        }

        fun close() {
            runCatching { manager.unregisterNetworkCallback(this) }
        }
    }

    @Command
    fun status(invoke: Invoke) {
        runAsync(invoke) {
            // 常规状态刷新绝不创建、等待或重置绑定。
            val state = readStatus()
            val result = JSObject().apply {
                put("running", state?.optBoolean("running") == true)
                put("recovery", state?.optString("recovery").orEmpty())
                put("ipv4", state?.optString("ipv4").orEmpty())
                put("profileId", state?.optString("instanceName")?.removePrefix("hppet-").orEmpty())
            }
            resolveOnUi(invoke, result)
        }
    }

    @Command
    fun info(invoke: Invoke) {
        runAsync(invoke) {
            val raw = if (checkRunning) bridge.current()?.networkInfo() else null
            resolveOnUi(invoke, JSObject().put("info", raw ?: "{}"))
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
            if (checkRunning) bridge.current()?.setFollowAppExit(args.value)
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    // 不把密钥放入 Intent、文件名或日志；由系统文件选择器授予单个目标文件的写权限。
    @Command
    fun exportScript(invoke: Invoke) {
        try {
            val args = invoke.parseArgs(ExportScriptArgs::class.java)
            if (args.copy) {
                val clip = ClipData.newPlainText("hppet 代理扩展脚本", args.script)
                clip.description.extras = PersistableBundle().apply {
                    putBoolean("android.content.extra.IS_SENSITIVE", true)
                }
                checkNotNull(activity.getSystemService(ClipboardManager::class.java)).setPrimaryClip(clip)
                invoke.resolve(JSObject().put("ok", true))
                return
            }
            val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                addCategory(Intent.CATEGORY_OPENABLE)
                type = "application/javascript"
                putExtra(Intent.EXTRA_TITLE, "hppet-easytier.js")
            }
            startActivityForResult(invoke, intent, "onScriptDestination")
        } catch (e: Exception) {
            invoke.reject("无法复制脚本或打开文件选择器：" + e.javaClass.simpleName)
        }
    }

    @ActivityCallback
    fun onScriptDestination(invoke: Invoke, result: ActivityResult) {
        val uri = result.data?.data
        if (result.resultCode != Activity.RESULT_OK || uri == null) {
            invoke.resolve(JSObject().put("ok", false))
            return
        }
        runAsync(invoke) {
            val args = invoke.parseArgs(ExportScriptArgs::class.java)
            val output = activity.contentResolver.openOutputStream(uri, "wt") ?: error("无法打开目标文件")
            output.bufferedWriter(Charsets.UTF_8).use { it.write(args.script) }
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    @Command
    fun installService(invoke: Invoke) {
        runAsync(invoke) {
            if (bridge.installed() != null && activity.packageManager.checkSignatures(
                    activity.packageName, SERVICE_PACKAGE) == PackageManager.SIGNATURE_NO_MATCH) {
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
                try {
                    activity.startActivity(intent)
                    invoke.resolve(JSObject().put("ok", true))
                } catch (e: Exception) {
                    invoke.reject("打开服务组件安装器失败：" + e.message)
                }
            }
        }
    }

    @Command
    fun uninstallService(invoke: Invoke) {
        try {
            if (bridge.installed() == null) {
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
            val info = bridge.installed()
            result.put("installed", info != null)
            result.put("supportsRecovery", info != null && bridge.supportsRecovery())
            result.put("version", info?.versionName.orEmpty())
            var running = false
            var error = ""
            if (info != null) {
                try {
                    bridge.validate(info)
                    val state = readStatus()
                    running = state?.optBoolean("running") == true
                    error = state?.optString("error").orEmpty()
                } catch (e: Exception) {
                    error = e.message ?: e.javaClass.simpleName
                }
            }
            result.put("running", running)
            result.put("error", error)
            resolveOnUi(invoke, result)
        }
    }

    @Command
    fun restartService(invoke: Invoke) {
        runAsync(invoke) {
            bridge.prepareRestart()
            bridge.current()?.let { remote ->
                // shutdown 会延迟退出。收到进程死亡信号前不能将旧 Binder 交给下一次连接。
                val died = CountDownLatch(1)
                val token = remote.asBinder()
                val death = IBinder.DeathRecipient { died.countDown() }
                token.linkToDeath(death, 0)
                try {
                    remote.shutdown()
                    check(died.await(3, TimeUnit.SECONDS)) { "VPN 服务组件未能退出，请稍后重试" }
                    bridge.release()
                } finally {
                    runCatching { token.unlinkToDeath(death, 0) }
                }
            }
            resolveOnUi(invoke, JSObject().put("ok", true))
        }
    }

    @Command
    fun restart(invoke: Invoke) {
        runAsync(invoke) {
            if (checkRunning) bridge.current()?.stop()
            resolveOnUi(invoke, JSObject().put("ok", true))
            Handler(Looper.getMainLooper()).postDelayed({
                runCatching { activity.finishAffinity() }
                Process.killProcess(Process.myPid())
            }, 350)
        }
    }
}