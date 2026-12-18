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
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import com.ylk.hppet.vpn.IVpnService
import com.ylk.hppet.vpn.VpnBridgeClient
import com.ylk.hppet.vpn.vpnNetwork
import com.ylk.hppet.vpn.vpnNetworkRequest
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
    private val worker = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "hppet-vpn-client").apply { isDaemon = true }
    }
    private val ui = Handler(Looper.getMainLooper())

    // 空闲服务包可能已被系统冻结，继续同步查询会触发
    // “Sync transaction while frozen” 杀进程。接管成功后再恢复读取。
    @Volatile private var checkRunning = true
    @Volatile private var recovering = false
    @Volatile private var lastStatus = JSONObject()

    private var connectLatch = CountDownLatch(0)
    private var connectResult: Pair<Int, Intent?>? = null
    private var scriptLatch: CountDownLatch? = null
    private var scriptUri: Uri? = null

    private val packages = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.data?.schemeSpecificPart != SERVICE_PACKAGE) return
            if (intent.action == Intent.ACTION_PACKAGE_REMOVED) {
                bridge.release("VPN 服务组件正在更新或已卸载")
            }
            HppetBridge.nativeServiceChanged()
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
        recovering = status.optString("recovery").isNotEmpty()
        checkRunning = status.optBoolean("running") || recovering
        lastStatus = status
        return status
    }

    /** 由 Rust 后台线程调用，可安全执行 Binder 查询。 */
    fun status(): String {
        val state = try {
            readStatus()
        } catch (t: Throwable) {
            Log.w(TAG, "read VPN status failed", t)
            null
        }
        return JSONObject().apply {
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
            "请先在设置中下载并选择 Android 内核"
        }
        bridge.validate(bridge.installed())
        val follow = args.optBoolean("followAppExit", false)
        // 服务组件已在运行说明系统授权仍有效，直接启动，省掉一次 Activity 往返。
        val foreground = bridge.supportsForegroundConnect() && bridge.current() == null
        val binder = if (foreground) {
            connectResult = null
            connectLatch = CountDownLatch(1)
            ui.post {
                try {
                    val intent = Intent("com.ylk.hppet.vpn.action.CONNECT")
                        .setComponent(VpnBridgeClient.CONNECT)
                    if (bridge.current() == null) {
                        intent.putExtras(Bundle().apply { putBinder("client", bridge.clientToken) })
                    }
                    activity.startActivityForResult(intent, REQUEST_CONNECT)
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
            checkNotNull(bridge.current()) { "VPN 服务组件在授权期间已断开，请重新连接" }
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
        startVpn(binder, args, follow, legacy = !foreground)
    }.get()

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
            put("waitForIpMs", args.optLong("waitForIpMs", 3_000))
            put("autoRecover", true)
        }

        val kernelPath = args.optString("kernelPath")
        check(kernelPath.isNotBlank() && File(kernelPath).isFile) {
            "请先在设置中下载并选择 Android 内核"
        }
        val kernelVersion = args.optString("kernelVersion", "selected")
        // 应用更新后系统可能回收过服务组件进程，旧的 binder 会在调用瞬间失败
        // （Transaction failed ... remote process probably died）；重新绑定再试一次。
        val installedKernel = runCatching {
            ParcelFileDescriptor.open(
                File(kernelPath),
                ParcelFileDescriptor.MODE_READ_ONLY,
            ).use { fd -> binder.installKernel(fd, kernelVersion) }
        }.getOrElse { first ->
            Log.w(TAG, "installKernel failed, rebinding", first)
            bridge.release("VPN 服务组件无响应，重新绑定")
            runCatching { bridge.wakeUp() }
            val fresh = bridge.bind(8_000)
                ?: throw IllegalStateException(
                    "把内核传递给 VPN 服务组件失败：${first.message}",
                    first,
                )
            runCatching {
                ParcelFileDescriptor.open(
                    File(kernelPath),
                    ParcelFileDescriptor.MODE_READ_ONLY,
                ).use { fd -> fresh.installKernel(fd, kernelVersion) }
            }.getOrElse { second ->
                throw IllegalStateException(
                    "把内核传递给 VPN 服务组件失败：${second.message}",
                    second,
                )
            }
        }
        check(installedKernel.isNotBlank()) { "VPN 服务组件没有返回内核路径" }
        payload.put("kernelPath", installedKernel)

        val response = JSONObject(binder.start(payload.toString(), follow))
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
            check(waitUntilRunning(binder, 25_000)) {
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
            "${activity.packageName}.fileprovider",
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

    fun restartService(): String = runInWorker {
        bridge.prepareRestart()
        bridge.current()?.let { remote ->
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
                activity.startActivityForResult(intent, REQUEST_SCRIPT)
            } catch (t: Throwable) {
                Log.w(TAG, "open script destination failed", t)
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
        File(activity.cacheDir, "vpn-service-${BuildConfig.VERSION_CODE}.apk")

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