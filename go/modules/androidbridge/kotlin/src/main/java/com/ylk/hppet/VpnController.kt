package com.ylk.hppet

import android.app.Activity
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.os.Build
import android.net.ConnectivityManager
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.os.PersistableBundle
import android.os.Process
import android.util.Log
import androidx.activity.ComponentActivity
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContract
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import com.ylk.hppet.vpn.IVpnService
import com.ylk.hppet.vpn.VpnBridgeClient
import com.ylk.hppet.vpn.vpnNetwork
import com.ylk.hppet.vpn.vpnNetworkRequest
import com.ylk.hppet.vpn.vpnStartBlockReason
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * 不依赖 Tauri 的 VPN 控制层：由 [HppetBridge] 从 Rust JNI 调用。
 *
 * 真正的 EasyTier 实例、TUN、内核和通知都在独立服务包 com.ylk.hppet.vpn 中，
 * 主包只负责 UI、安装/授权引导与透传参数。
 */
class VpnController(private val activity: Activity) {
    companion object {
        private const val TAG = "hppet-vpn"
        private const val SERVICE_PACKAGE = VpnBridgeClient.PACKAGE
        private const val SERVICE_ASSET = "vpn-service.apk"
        private const val REQUEST_CONNECT = 0x5150
        private const val REQUEST_SCRIPT = 0x5151
    }

    private val bridge = VpnBridgeClient(activity.applicationContext)

    // ---- 事件订阅：主界面去轮询 ----
    // 内核事件与状态变化由服务包以 JSON 推到这里。
    @Volatile private var eventListener: ((String) -> Unit)? = null

    // 服务层控制信号（与内核事件分开），包括绑定就绪、连接断开和组件更新。
    @Volatile private var serviceControlListener: ((String) -> Unit)? = null

    /** Go 侧订阅服务层控制信号；null 取消订阅。 */
    fun setServiceControlListener(listener: ((String) -> Unit)?) {
        serviceControlListener = listener
    }

    private val binderEventCallback = object : com.ylk.hppet.vpn.IVpnEventCallback.Stub() {
        override fun onEvent(eventJson: String?) {
            val json = eventJson ?: return
            eventListener?.invoke(json)
        }
    }

    private fun registerEventCallback(binder: IVpnService) {
        runCatching { binder.setEventCallback(binderEventCallback) }
            .onFailure { Log.w(TAG, "register event callback failed", it) }
    }

    @Volatile private var replacingKernel = false

    private fun onBinderLost() {
        if (replacingKernel) return
        checkRunning = false
        recovering = false
        lastStatus = JSONObject().put("running", false)
        serviceControlListener?.invoke("""{"type":"service_disconnected"}""")
    }

    /** Go 侧订阅服务包事件；listener 为 null 表示取消订阅。 */
    fun setEventListener(listener: ((String) -> Unit)?) {
        eventListener = listener
        if (listener != null) {
            // 订阅晚于连接时，binder 已就绪则重新注册一次事件回调。
            runCatching { bridge.current() }.getOrNull()?.let { registerEventCallback(it) }
        }
    }

    private val worker = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "hppet-vpn-client").apply { isDaemon = true }
    }
    private val ui = Handler(Looper.getMainLooper())

    // 空闲服务包可能已被系统冻结，继续同步查询会触发
    // “Sync transaction while frozen” 杀进程。接管成功后再恢复读取。
    @Volatile private var checkRunning = false
    @Volatile private var recovering = false
    @Volatile private var lastStatus = JSONObject()

    private var connectLatch = CountDownLatch(0)
    private var connectResult: Pair<Int, Intent?>? = null
    private var scriptLatch: CountDownLatch? = null
    private var scriptUri: Uri? = null

    // mygo 宿主不转发 onActivityResult，直接向 ComponentActivity 的
    // ActivityResultRegistry 注册授权页与文件保存选择器。
    private val connectLauncher: ActivityResultLauncher<Intent>? =
        (activity as? ComponentActivity)?.activityResultRegistry?.register(
            "hppet.vpn.connect",
            object : ActivityResultContract<Intent, Pair<Int, Intent?>>() {
                override fun createIntent(context: Context, input: Intent): Intent = input
                override fun parseResult(resultCode: Int, intent: Intent?): Pair<Int, Intent?> =
                    resultCode to intent
            },
        ) { result ->
            connectResult = result
            connectLatch.countDown()
        }

    private val scriptLauncher: ActivityResultLauncher<Intent>? =
        (activity as? ComponentActivity)?.activityResultRegistry?.register(
            "hppet.vpn.exportScript",
            object : ActivityResultContract<Intent, Uri?>() {
                override fun createIntent(context: Context, input: Intent): Intent = input
                override fun parseResult(resultCode: Int, intent: Intent?): Uri? =
                    if (resultCode == Activity.RESULT_OK) intent?.data else null
            },
        ) { uri ->
            scriptUri = uri
            scriptLatch?.countDown()
        }

    private val packages = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.data?.schemeSpecificPart != SERVICE_PACKAGE) return
            if (intent.action == Intent.ACTION_PACKAGE_REMOVED) {
                bridge.release("VPN 服务组件正在更新或已卸载")
            }
            HppetBridge.nativeServiceChanged()
            serviceControlListener?.invoke("""{"type":"service_package_changed"}""")
        }
    }

    init {
        bridge.onBinderReady = { binder ->
            checkRunning = true
            registerEventCallback(binder)
            // 恢复绑定可能晚于主包第一次查询，此时已运行的内核不一定再有节点事件。
            ui.post { serviceControlListener?.invoke("""{"type":"service_connected"}""") }
        }
        bridge.onBinderGone = { onBinderLost() }
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_PACKAGE_ADDED)
            addAction(Intent.ACTION_PACKAGE_REMOVED)
            addAction(Intent.ACTION_PACKAGE_CHANGED)
            addAction(Intent.ACTION_PACKAGE_REPLACED)
            addDataScheme("package")
        }
        try {
            ContextCompat.registerReceiver(
                activity,
                packages,
                filter,
                ContextCompat.RECEIVER_NOT_EXPORTED,
            )
        } catch (t: Throwable) {
            Log.w(TAG, "register package receiver failed", t)
        }
        worker.execute {
            runCatching { bridge.restore() }
                .onFailure { Log.w(TAG, "restore VPN bridge failed", it) }
        }
    }

    fun shutdown() {
        runCatching { activity.unregisterReceiver(packages) }
        bridge.release()
        worker.shutdownNow()
    }

    fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        when (requestCode) {
            REQUEST_CONNECT -> {
                connectResult = resultCode to data
                connectLatch.countDown()
            }
            REQUEST_SCRIPT -> {
                scriptUri = if (resultCode == Activity.RESULT_OK) data?.data else null
                scriptLatch?.countDown()
            }
        }
    }

    private fun readStatus(): JSONObject? {
        if (!checkRunning) return null
        val remote = bridge.current() ?: return null
        val status = JSONObject(remote.status())
        check(status.opt("running") is Boolean) { "VPN 服务未返回运行状态" }
        recovering = status.optString("recovery").isNotEmpty()
        checkRunning = status.optBoolean("running") || recovering
        lastStatus = status
        return status
    }

    /** Binder 暂时不可读时通知主包重试，显式断开才清除会话。 */
    fun status(): String {
        val state = try {
            readStatus()
        } catch (t: Throwable) {
            Log.w(TAG, "read VPN status failed", t)
            null
        }
        return JSONObject().apply {
            put("unavailable", state == null && checkRunning)
            put("running", state?.optBoolean("running") == true)
            put("recovery", state?.optString("recovery").orEmpty())
            put("ipv4", state?.optString("ipv4").orEmpty())
            put("profileId", state?.optString("instanceName")?.removePrefix("hppet-").orEmpty())
        }.toString()
    }

    fun info(): String = try {
        if (checkRunning) bridge.current()?.networkInfo() ?: "{}" else "{}"
    } catch (t: Throwable) {
        Log.w(TAG, "read VPN info failed", t)
        "{}"
    }

    /** 阻塞调用：启动服务组件、请求系统 VPN 授权并开始组网。 */
    fun start(payloadJson: String): String = runInWorker {
        val args = JSONObject(payloadJson)
        val kernelPath = args.optString("kernelPath")
        check(kernelPath.isNotBlank() && File(kernelPath).isFile) {
            "Android 内核尚未就绪，请重启应用"
        }
        bridge.validate(bridge.installed())
        // 其他 VPN 占着系统 VPN 时直接失败。放到授权页里检查的话，要先冷启动
        // 服务组件并完成绑定，开关会灰好几秒，看起来像点不动。
        activity.vpnStartBlockReason()?.let { throw IllegalStateException(it) }
        val follow = args.optBoolean("followAppExit", false)
        // 同名 .so 即使已经替换，存活的服务进程也会继续使用旧映射。
        // 只在下一次主动连接时处理，不在打开主应用或恢复已连接会话时打断 VPN。
        val state = activity.getSharedPreferences("vpn-kernel", Context.MODE_PRIVATE)
        val digest = runCatching { File("$kernelPath.sha256").readText().trim() }.getOrNull()
        val build = digest?.takeIf { it.length == 64 }?.let { args.optString("kernelVersion") + ":" + it }
        val changed = build == null || state.getString("loaded", null) != build
        if (changed && bridge.current() != null) {
            replacingKernel = true
            try {
                shutdownService(requireIdle = true)
            } finally {
                replacingKernel = false
            }
        }
        // 服务组件已在运行说明系统授权仍有效，直接启动，省掉一次 Activity 往返。
        val foreground = bridge.supportsForegroundConnect() && bridge.current() == null
        val binder = if (foreground) {
            // 服务组件刚被系统回收时，首次绑定经常超时；重试一次再放弃，
            // 用户就不用「等一会再点」。
            var attempt = 0
            var connected: IVpnService? = null
            while (connected == null) {
                try {
                    connected = connectForeground()
                } catch (e: Exception) {
                    attempt++
                    if (attempt >= 2) throw e
                    Log.w(TAG, "foreground connect failed, retrying", e)
                    Thread.sleep(300)
                }
            }
            connected
        } else {
            // 服务组件空闲时会被系统冻结，同步 Binder 调用会直接把它杀掉
            // （Sync transaction while frozen），先发广播唤醒再绑定。
            if (bridge.current() != null) {
                runCatching { bridge.wakeUp() }
            }
            checkNotNull(bridge.bind()) {
                "VPN 服务组件绑定失败，请在设置中重装服务组件"
            }
        }
        startVpn(binder, args, follow, legacy = !foreground).also {
            if (changed) state.edit().putString("loaded", build).apply()
        }
    }.get()

    /** 启动服务包里的授权页并等它返回控制 Binder；超时或失败抛异常。 */
    private fun connectForeground(): IVpnService {
        connectResult = null
        connectLatch = CountDownLatch(1)
        ui.post {
            try {
                val intent = Intent("com.ylk.hppet.vpn.action.CONNECT")
                    .setComponent(VpnBridgeClient.CONNECT)
                if (bridge.current() == null) {
                    intent.putExtras(Bundle().apply { putBinder("client", bridge.clientToken) })
                }
                val launcher = connectLauncher ?: error("当前宿主不支持系统授权界面")
                launcher.launch(intent)
            } catch (t: Throwable) {
                Log.w(TAG, "start VPN activity failed", t)
                connectResult = Activity.RESULT_CANCELED to null
                connectLatch.countDown()
            }
        }
        check(connectLatch.await(120, TimeUnit.SECONDS)) {
            "系统未返回 VPN 授权结果，请检查关联启动权限"
        }
        val (code, data) = connectResult ?: (Activity.RESULT_CANCELED to null)
        check(code == Activity.RESULT_OK) {
            data?.getStringExtra("error") ?: "系统未完成 VPN 授权，请检查关联启动权限"
        }
        data?.extras?.getBinder("bridge")?.let { bridge.acceptForeground(it) }
        return checkNotNull(bridge.current()) { "VPN 服务组件在授权期间已断开，请重新连接" }
    }

    private fun startVpn(
        binder: IVpnService,
        args: JSONObject,
        follow: Boolean,
        legacy: Boolean,
    ): String {
        val payload = JSONObject().apply {
            put("instanceName", args.optString("instanceName"))
            put("config", args.optString("config"))
            put("ipv4", args.optNullableString("ipv4"))
            put("ipv6", args.optNullableString("ipv6"))
            put("routes", args.optJSONArray("routes") ?: JSONArray())
            put("dns", args.optJSONArray("dns") ?: JSONArray())
            put("mtu", args.optInt("mtu", 1300))
            put("title", args.optString("title", "hppet"))
            put("text", args.optString("text", "组网运行中"))
            put("waitForIpMs", args.optLong("waitForIpMs", 30_000))
            put("autoRecover", true)
        }

        val kernelPath = args.optString("kernelPath")
        check(kernelPath.isNotBlank() && File(kernelPath).isFile) {
            "Android 内核尚未就绪，请重启应用"
        }
        val kernelVersion = args.optString("kernelVersion", "selected")
        // 应用更新后系统可能回收过服务组件进程，旧的 binder 会在调用瞬间失败
        // （Transaction failed ... remote process probably died）；重新绑定再试一次。
        var remote = binder
        val installedKernel = runCatching {
            ParcelFileDescriptor.open(
                File(kernelPath),
                ParcelFileDescriptor.MODE_READ_ONLY,
            ).use { fd -> binder.installKernel(fd, kernelVersion) }
        }.getOrElse { first ->
            Log.w(TAG, "installKernel failed, rebinding", first)
            bridge.release("VPN 服务组件无响应，重新绑定")
            runCatching { bridge.wakeUp() }
            remote = bridge.bind(8_000)
                ?: throw IllegalStateException(
                    "把内核传递给 VPN 服务组件失败：${first.message}",
                    first,
                )
            runCatching {
                ParcelFileDescriptor.open(
                    File(kernelPath),
                    ParcelFileDescriptor.MODE_READ_ONLY,
                ).use { fd -> remote.installKernel(fd, kernelVersion) }
            }.getOrElse { second ->
                throw IllegalStateException(
                    "把内核传递给 VPN 服务组件失败：${second.message}",
                    second,
                )
            }
        }
        check(installedKernel.isNotBlank()) { "VPN 服务组件没有返回内核路径" }
        payload.put("kernelPath", installedKernel)

        val response = JSONObject(remote.start(payload.toString(), follow))
        if (response.optBoolean("needPermission")) {
            check(legacy) { "系统 VPN 授权已失效，请重新连接" }
            ui.post {
                runCatching {
                    activity.startActivity(
                        Intent().setComponent(
                            ComponentName(
                                SERVICE_PACKAGE,
                                "$SERVICE_PACKAGE.VpnPermissionActivity",
                            ),
                        ),
                    )
                }
            }
            // 系统授权时间之外还要留出服务端等待 DHCP 和建立 TUN 的时间。
            check(waitUntilRunning(remote, 25_000L + payload.getLong("waitForIpMs").coerceIn(0L, 30_000L))) {
                "VPN 授权未完成或连接超时"
            }
        } else if (!response.optBoolean("ok")) {
            throw IllegalStateException(response.optString("error", "安卓 VPN 启动失败"))
        }

        recovering = false
        checkRunning = true
        lastStatus = JSONObject()
            .put("running", true)
            .put("ipv4", response.optString("ipv4", ""))
            .put("instanceName", args.optString("instanceName"))
        return JSONObject()
            .put("ok", true)
            .put("ipv4", response.optString("ipv4", ""))
            .toString()
    }

    private fun waitUntilRunning(binder: IVpnService, timeoutMs: Long): Boolean {
        val deadline = android.os.SystemClock.elapsedRealtime() + timeoutMs
        while (android.os.SystemClock.elapsedRealtime() < deadline) {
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

    /** 阻塞调用：停止组网并等待系统释放 VPN 网络。 */
    fun stop(): String = runInWorker {
        val remote = checkNotNull(bridge.current()) {
            "VPN 服务组件已断开，无法确认停止结果"
        }
        val release = runCatching { if (recovering) null else watchVpnRelease() }
            .onFailure { Log.w(TAG, "Cannot watch VPN release", it) }
            .getOrNull()
        try {
            remote.stop()
            checkRunning = false
            recovering = false
            lastStatus = JSONObject().put("running", false)
            release?.await()
        } finally {
            release?.close()
        }
        JSONObject().put("ok", true).toString()
    }.get()

    private fun watchVpnRelease(): VpnRelease? {
        val manager = activity.getSystemService(ConnectivityManager::class.java) ?: return null
        val network = manager.vpnNetwork() ?: return null
        return VpnRelease(manager, network).also {
            manager.registerNetworkCallback(vpnNetworkRequest(), it)
        }
    }

    private class VpnRelease(
        private val manager: ConnectivityManager,
        private val network: android.net.Network,
    ) : ConnectivityManager.NetworkCallback() {
        private val lost = CountDownLatch(1)

        override fun onLost(network: android.net.Network) {
            if (network == this.network) lost.countDown()
        }

        fun await() {
            if (manager.getNetworkCapabilities(network) != null) {
                lost.await(1, TimeUnit.SECONDS)
            }
        }

        fun close() {
            runCatching { manager.unregisterNetworkCallback(this) }
        }
    }

    fun setFollowAppExit(value: Boolean): String = runInWorker {
        if (checkRunning) bridge.current()?.setFollowAppExit(value)
        JSONObject().put("ok", true).toString()
    }.get()

    fun serviceStatus(): String = runInWorker {
        val result = JSONObject()
        val info = bridge.installed()
        result.put("installed", info != null)
        result.put("supportsRecovery", info != null && bridge.supportsRecovery())
        result.put("version", info?.versionName.orEmpty())
        val bundled = bundledServicePackage()
        result.put("bundledVersion", bundled?.versionName.orEmpty())
        result.put(
            "updateAvailable",
            info != null && bundled != null && packageVersionCode(bundled) > packageVersionCode(info),
        )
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
        result.toString()
    }.get()

    fun installService(): String = runInWorker {
        if (bridge.installed() != null && activity.packageManager.checkSignatures(
                activity.packageName,
                SERVICE_PACKAGE,
            ) == PackageManager.SIGNATURE_NO_MATCH
        ) {
            ui.post {
                runCatching {
                    activity.startActivity(
                        Intent(Intent.ACTION_DELETE, Uri.parse("package:$SERVICE_PACKAGE")),
                    )
                }
            }
            error("服务组件签名与当前应用不一致，已打开卸载界面；卸载后再重新安装")
        }

        val output = serviceAssetFile()
        activity.assets.open(SERVICE_ASSET).use { input ->
            output.outputStream().use { input.copyTo(it) }
        }
        val uri = FileProvider.getUriForFile(
            activity,
            "${activity.packageName}.mygo.files",
            output,
        )
        val intent = Intent(Intent.ACTION_VIEW)
            .setDataAndType(uri, "application/vnd.android.package-archive")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        ui.post {
            try {
                activity.startActivity(intent)
            } catch (t: Throwable) {
                Log.w(TAG, "open service installer failed", t)
            }
        }
        JSONObject().put("ok", true).toString()
    }.get()

    fun uninstallService(): String = runInWorker {
        if (bridge.installed() != null) {
            ui.post {
                runCatching {
                    activity.startActivity(
                        Intent(Intent.ACTION_DELETE, Uri.parse("package:$SERVICE_PACKAGE")),
                    )
                }
            }
        }
        JSONObject().put("ok", true).toString()
    }.get()

    private fun shutdownService(requireIdle: Boolean) {
        bridge.prepareRestart()
        bridge.current()?.let { remote ->
            if (requireIdle) {
                val status = JSONObject(remote.status())
                check(!status.optBoolean("running") && status.optString("recovery").isEmpty()) {
                    "请先断开当前组网，再启用新内核"
                }
                Log.i(TAG, "restarting idle VPN service for updated embedded kernel")
            }
            val died = CountDownLatch(1)
            val token = remote.asBinder()
            val death = IBinder.DeathRecipient { died.countDown() }
            token.linkToDeath(death, 0)
            try {
                remote.shutdown()
                check(died.await(3, TimeUnit.SECONDS)) {
                    "VPN 服务组件未能退出，请稍后重试"
                }
                bridge.release()
            } finally {
                runCatching { token.unlinkToDeath(death, 0) }
            }
        }
    }

    fun restartService(): String = runInWorker {
        shutdownService(requireIdle = false)
        JSONObject().put("ok", true).toString()
    }.get()

    fun restart(): String = runInWorker {
        if (checkRunning) bridge.current()?.stop()
        ui.postDelayed({
            // 先拉起新实例，再退出旧进程，避免用户看到应用被关闭。
            val intent = activity.packageManager.getLaunchIntentForPackage(activity.packageName)
            if (intent != null) {
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
                runCatching { activity.startActivity(intent) }
            }
            runCatching { activity.finishAffinity() }
            Process.killProcess(Process.myPid())
        }, 350)
        JSONObject().put("ok", true).toString()
    }.get()

    /** copy=true 复制到剪贴板；copy=false 用系统文件选择器保存（SAF）。 */
    fun exportScript(script: String, copy: Boolean): String {
        if (copy) {
            val clip = ClipData.newPlainText("hppet 代理扩展脚本", script)
            clip.description.extras = PersistableBundle().apply {
                putBoolean("android.content.extra.IS_SENSITIVE", true)
            }
            val manager = checkNotNull(
                activity.getSystemService(ClipboardManager::class.java),
            ) { "剪贴板不可用" }
            manager.setPrimaryClip(clip)
            return "true"
        }
        scriptLatch = CountDownLatch(1)
        scriptUri = null
        ui.post {
            try {
                val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                    addCategory(Intent.CATEGORY_OPENABLE)
                    type = "application/javascript"
                    putExtra(Intent.EXTRA_TITLE, "hppet-easytier.js")
                }
                val launcher = scriptLauncher ?: error("当前宿主不支持文件选择器")
                launcher.launch(intent)
            } catch (t: Throwable) {
                Log.w(TAG, "open script destination failed", t)
                scriptUri = null
                scriptLatch?.countDown()
            }
        }
        val latch = checkNotNull(scriptLatch) { "无法打开文件选择器" }
        check(latch.await(120, TimeUnit.SECONDS)) { "系统未返回文件选择结果" }
        val uri = scriptUri ?: return "false"
        val output = activity.contentResolver.openOutputStream(uri, "wt")
            ?: error("无法打开目标文件")
        output.bufferedWriter(Charsets.UTF_8).use { it.write(script) }
        return "true"
    }

    /** 内置服务组件的包信息（assets 里的安装包）。 */
    private fun bundledServicePackage(): PackageInfo? = runCatching {
        val file = serviceAssetFile()
        if (!file.exists() || file.length() == 0L) {
            activity.assets.open(SERVICE_ASSET).use { input ->
                file.outputStream().use { output -> input.copyTo(output) }
            }
        }
        activity.packageManager.getPackageArchiveInfo(file.absolutePath, 0)
    }.getOrNull()

    /** 解压后的服务组件缓存文件名带主包版本，升级后自动换新，不会读到旧缓存。 */
    private fun serviceAssetFile(): File =
        File(activity.cacheDir, "vpn-service-${appVersionCode()}.apk")

    private fun appVersionCode(): Long {
        val info = activity.packageManager.getPackageInfo(activity.packageName, 0)
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            info.longVersionCode
        } else {
            @Suppress("DEPRECATION")
            info.versionCode.toLong()
        }
    }

    private fun packageVersionCode(info: PackageInfo?): Long {
        if (info == null) return 0L
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            info.longVersionCode
        } else {
            @Suppress("DEPRECATION")
            info.versionCode.toLong()
        }
    }

    /** org.json 的 optString 会把 JSON null 变成字面量 "null"，这里还原成空串。 */
    private fun JSONObject.optNullableString(key: String): String =
        optString(key).takeUnless { it == "null" } ?: ""

    private fun <T> runInWorker(block: () -> T) = worker.submit(block)
}
