package com.ylk.hppet.vpn

import android.Manifest
import android.app.Activity
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Process
import android.util.Log
import androidx.activity.result.ActivityResult
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat
import app.tauri.annotation.ActivityCallback
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import org.json.JSONArray
import org.json.JSONObject
import java.util.concurrent.CountDownLatch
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
    var followAppExit: Boolean = false
}

@InvokeArg
class FollowAppExitArgs {
    var value: Boolean = false
}

/**
 * Tauri 侧的轻量客户端：真正的 EasyTier 实例、TUN 和路由监测都在
 * [EasyTierVpnService] 的 :vpn 独立进程里。这里只负责授权、绑定服务、
 * 透传启动参数和查询状态，所以 UI 进程被杀不会带走组网连接。
 */
@TauriPlugin
class VpnPlugin(private val activity: Activity) : Plugin(activity) {
    companion object {
        private const val TAG = "hppet-vpn-plugin"
    }

    private var pendingStartArgs: StartVpnArgs? = null

    @Volatile
    private var service: IVpnService? = null

    @Volatile
    private var bound = false

    @Volatile
    private var serviceLatch = CountDownLatch(1)

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, binder: IBinder?) {
            service = IVpnService.Stub.asInterface(binder)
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

    private fun bindService() {
        if (bound) return
        try {
            serviceLatch = CountDownLatch(1)
            val intent = Intent(activity, VpnBridgeService::class.java)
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

    private fun withService(timeoutMs: Long = 4_000): IVpnService? {
        service?.let { return it }
        bindService()
        return try {
            if (serviceLatch.await(timeoutMs, TimeUnit.MILLISECONDS)) service else null
        } catch (_: InterruptedException) {
            null
        }
    }

    @Command
    fun start(invoke: Invoke) {
        try {
            val args = invoke.parseArgs(StartVpnArgs::class.java)
            val prepare = VpnService.prepare(activity)
            if (prepare != null) {
                pendingStartArgs = args
                startActivityForResult(invoke, prepare, "vpnPermissionResult")
                return
            }
            doStart(invoke, args)
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "启动 VPN 失败")
        }
    }

    @ActivityCallback
    fun vpnPermissionResult(invoke: Invoke, result: ActivityResult) {
        val args = pendingStartArgs
        pendingStartArgs = null
        if (result.resultCode == Activity.RESULT_OK && args != null) {
            doStart(invoke, args)
        } else {
            invoke.reject("用户拒绝了 VPN 授权")
        }
    }

    private fun doStart(invoke: Invoke, args: StartVpnArgs) {
        requestNotificationPermission()
        val binder = withService()
        if (binder == null) {
            invoke.reject("VPN 服务未就绪，请稍后重试")
            return
        }
        try {
            // 先让 :vpn 进入前台，避免 Android 的 5 秒前台服务限制；
            // 真正的启动结果由 Binder 同步返回。
            val prepare = Intent(activity, EasyTierVpnService::class.java).apply {
                action = EasyTierVpnService.ACTION_PREPARE
            }
            ContextCompat.startForegroundService(activity, prepare)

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
            val raw = binder.start(payload.toString(), args.followAppExit)
            val response = JSONObject(raw)
            if (!response.optBoolean("ok")) {
                EasyTierVpnService.requestStop(activity)
                invoke.reject(response.optString("error", "安卓 VPN 启动失败"))
                return
            }
            val result = JSObject()
            result.put("ok", true)
            result.put("ipv4", response.optString("ipv4"))
            invoke.resolve(result)
        } catch (t: Throwable) {
            EasyTierVpnService.requestStop(activity)
            invoke.reject(t.message ?: "启动 VPN 失败")
        }
    }

    private fun requestNotificationPermission() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        val granted = ContextCompat.checkSelfPermission(
            activity,
            Manifest.permission.POST_NOTIFICATIONS,
        ) == PackageManager.PERMISSION_GRANTED
        if (granted) return
        ActivityCompat.requestPermissions(
            activity,
            arrayOf(Manifest.permission.POST_NOTIFICATIONS),
            1001,
        )
    }

    @Command
    fun stop(invoke: Invoke) {
        try {
            withService()?.stop()
            invoke.resolve(JSObject().put("ok", true))
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "停止 VPN 失败")
        }
    }

    @Command
    fun status(invoke: Invoke) {
        val result = JSObject()
        try {
            val raw = withService()?.status()
            val json = if (raw.isNullOrBlank()) JSONObject() else JSONObject(raw)
            result.put("running", json.optBoolean("running", false))
            result.put("error", json.optString("error", ""))
        } catch (t: Throwable) {
            result.put("running", false)
            result.put("error", t.message ?: "")
        }
        invoke.resolve(result)
    }

    @Command
    fun info(invoke: Invoke) {
        try {
            val raw = withService()?.networkInfo() ?: "{}"
            invoke.resolve(JSObject().put("info", raw))
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "读取组网信息失败")
        }
    }

    @Command
    fun setFollowAppExit(invoke: Invoke) {
        try {
            val args = invoke.parseArgs(FollowAppExitArgs::class.java)
            withService()?.setFollowAppExit(args.value)
            invoke.resolve(JSObject().put("ok", true))
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "更新服务设置失败")
        }
    }

    @Command
    fun restart(invoke: Invoke) {
        try {
            runCatching { withService()?.stop() }
            invoke.resolve(JSObject().put("ok", true))
            Handler(Looper.getMainLooper()).postDelayed({
                runCatching { EasyTierVpnService.requestStop(activity) }
                runCatching { activity.finishAffinity() }
                Process.killProcess(Process.myPid())
            }, 350)
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "重启应用失败")
        }
    }
}