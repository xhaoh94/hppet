package com.ylk.hppet.vpn

import android.app.Activity
import android.content.Context
import android.net.VpnService
import android.os.Handler
import android.os.Looper
import android.os.Process
import android.util.Log
import androidx.activity.result.ActivityResult
import app.tauri.annotation.ActivityCallback
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import com.easytier.jni.EasyTierJNI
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
}

@TauriPlugin
class VpnPlugin(private val activity: Activity) : Plugin(activity) {
    companion object {
        private const val TAG = "hppet-vpn-plugin"
    }

    private var pendingStartArgs: StartVpnArgs? = null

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
        Thread {
            var coreStarted = false
            try {
                EasyTierJNI.ensureLoaded(args.kernelPath)
                val parseResult = EasyTierJNI.parseConfig(args.config)
                if (parseResult != 0) {
                    throw RuntimeException(EasyTierJNI.getLastError() ?: "配置解析失败")
                }

                val runResult = EasyTierJNI.runNetworkInstance(args.config)
                if (runResult != 0) {
                    throw RuntimeException(EasyTierJNI.getLastError() ?: "EasyTier 启动失败")
                }
                coreStarted = true

                var ipv4 = args.ipv4?.trim().orEmpty()
                if (ipv4.isEmpty()) {
                    ipv4 = waitForVirtualIp(args.instanceName, args.waitForIpMs)
                        ?: throw RuntimeException("等待虚拟 IP 超时，请在配置中设置固定虚拟 IP")
                }

                Log.d(TAG, "starting EasyTierVpnService ipv4=$ipv4")
                val params = VpnParams(
                    instanceName = args.instanceName,
                    ipv4s = listOf(ipv4),
                    ipv6s = listOfNotNull(args.ipv6?.trim()?.takeIf { it.isNotEmpty() }),
                    routes = args.routes.toList(),
                    dnsServers = args.dns.toList(),
                    mtu = args.mtu,
                    title = args.title,
                    text = args.text,
                )
                val latch = CountDownLatch(1)
                var serviceError: String? = null
                EasyTierVpnService.startCallback = { ok, error ->
                    if (!ok) serviceError = error ?: "VPN 服务启动失败"
                    latch.countDown()
                }
                EasyTierVpnService.start(activity, params)
                if (!latch.await(8, TimeUnit.SECONDS)) {
                    serviceError = "VPN 服务启动超时"
                }
                if (serviceError != null) {
                    throw RuntimeException(serviceError)
                }

                val result = JSObject()
                result.put("ok", true)
                result.put("ipv4", ipv4)
                activity.runOnUiThread { invoke.resolve(result) }
            } catch (t: Throwable) {
                if (coreStarted) {
                    runCatching { EasyTierJNI.deleteNetworkInstance(args.instanceName) }
                }
                val message = t.message ?: t.javaClass.simpleName
                activity.runOnUiThread { invoke.reject(message) }
            }
        }.start()
    }

    private fun waitForVirtualIp(instanceName: String, timeoutMs: Long): String? {
        val deadline = System.currentTimeMillis() + timeoutMs.coerceAtLeast(1000)
        while (System.currentTimeMillis() < deadline) {
            val raw = runCatching { EasyTierJNI.collectNetworkInfos(20) }.getOrNull()
            if (!raw.isNullOrBlank()) {
                parseVirtualIp(raw, instanceName)?.let { return it }
            }
            Thread.sleep(300)
        }
        return null
    }

    private fun parseVirtualIp(raw: String, instanceName: String): String? {
        return try {
            val root = JSONObject(raw)
            val map = root.optJSONObject("map") ?: root
            val key = when {
                map.has(instanceName) -> instanceName
                map.keys().hasNext() -> map.keys().next()
                else -> return null
            }
            val info = map.optJSONObject(key) ?: return null
            val node = info.optJSONObject("my_node_info") ?: info
            val v4 = node.optJSONObject("virtual_ipv4") ?: return null
            val addr = v4.optJSONObject("address")?.optLong("addr", 0L)
                ?: v4.optLong("addr", 0L)
            if (addr == 0L) return null
            val ip = listOf(
                (addr shr 24) and 0xff,
                (addr shr 16) and 0xff,
                (addr shr 8) and 0xff,
                addr and 0xff,
            ).joinToString(".")
            val prefix = v4.optInt("network_length", 24)
            "$ip/$prefix"
        } catch (_: Throwable) {
            null
        }
    }

    @Command
    fun stop(invoke: Invoke) {
        try {
            if (EasyTierVpnService.instance != null) {
                EasyTierVpnService.stop(activity)
            }
            val names = if (EasyTierJNI.isLoaded()) {
                runCatching { EasyTierJNI.listInstances(20) }.getOrNull()
            } else {
                null
            }
            if (!names.isNullOrBlank()) {
                runCatching {
                    val root = JSONObject(names)
                    val iterator = root.keys()
                    while (iterator.hasNext()) {
                        val name = iterator.next()
                        runCatching { EasyTierJNI.deleteNetworkInstance(name) }
                    }
                }
            }
            invoke.resolve(JSObject().put("ok", true))
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "停止 VPN 失败")
        }
    }

    @Command
    fun status(invoke: Invoke) {
        val running = EasyTierVpnService.instance?.isRunning() == true
        val result = JSObject()
        result.put("running", running)
        result.put("error", EasyTierVpnService.lastError)
        invoke.resolve(result)
    }

    @Command
    fun info(invoke: Invoke) {
        try {
            if (!EasyTierJNI.isLoaded()) {
                invoke.resolve(JSObject().put("info", "{}"))
                return
            }
            val raw = EasyTierJNI.collectNetworkInfos(20) ?: "{}"
            val result = JSObject()
            result.put("info", raw)
            invoke.resolve(result)
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "读取组网信息失败")
        }
    }

    @Command
    fun restart(invoke: Invoke) {
        try {
            val context = activity.applicationContext
            invoke.resolve(JSObject().put("ok", true))
            Handler(Looper.getMainLooper()).postDelayed({
                runCatching { EasyTierVpnService.stop(context) }
                runCatching { activity.finishAffinity() }
                Process.killProcess(Process.myPid())
            }, 350)
        } catch (t: Throwable) {
            invoke.reject(t.message ?: "重启应用失败")
        }
    }

}