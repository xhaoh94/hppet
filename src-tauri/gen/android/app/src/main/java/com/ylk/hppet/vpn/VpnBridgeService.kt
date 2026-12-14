package com.ylk.hppet.vpn

import android.app.Service
import android.content.Intent
import android.os.IBinder
import android.util.Log
import org.json.JSONObject

/**
 * UI 进程与 :vpn 进程之间的 Binder 桥。
 *
 * 不能直接重写 EasyTierVpnService.onBind：VpnService 的系统绑定依赖
 * 它自己的 Binder。这里单独放一个普通 Service，和 VpnService 同进程，
 * 由它在进程内调用 EasyTierVpnService 的启动/停止/状态方法。
 */
class VpnBridgeService : Service() {
    private val binder = object : IVpnService.Stub() {
        override fun start(argsJson: String, followAppExit: Boolean): String {
            val vpn = awaitVpnService()
                ?: return errorJson("VPN 服务未启动")
            return vpn.startFromBinder(argsJson, followAppExit)
        }

        override fun stop() {
            EasyTierVpnService.instance?.stopVpn(deleteInstance = true)
        }

        override fun status(): String =
            EasyTierVpnService.instance?.statusJson() ?: offlineJson()

        override fun networkInfo(): String =
            EasyTierVpnService.instance?.networkInfoJson() ?: "{}"

        override fun setFollowAppExit(followAppExit: Boolean) {
            EasyTierVpnService.instance?.setFollowAppExit(followAppExit)
        }
    }

    override fun onBind(intent: Intent?): IBinder = binder

    override fun onDestroy() {
        Log.i("hppet-vpn", "bridge onDestroy")
        super.onDestroy()
    }

    private fun awaitVpnService(): EasyTierVpnService? {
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