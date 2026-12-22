package com.ylk.hppet.vpn

import android.content.Context
import android.content.Intent
import android.util.Log

/**
 * 服务包 → 主包的事件出口（广播）。
 *
 * 主包订阅 com.ylk.hppet.vpn.action.EVENT 后，内核实例事件与状态变化都从
 * 这里以单条 JSON 推给主包，替代主包的定时轮询：
 * {"type":"peer_added","running":true,"ipv4":"...","instanceName":"...","error":""}
 *
 * type 取值：内核事件名（peer_added / peer_removed / peer_conn_added /
 * peer_conn_removed / dhcp_ip_changed / proxy_cidrs_updated / event_lagged 等）
 * 与 state_changed（运行状态、虚拟 IP、恢复状态变化）。
 *
 * 广播要求发送方持有主包声明的 CONNECT_VPN 签名权限；服务包同签名安装，
 * 在清单里 uses-permission 即可获得。
 *
 * 说明：早期方案走 IVpnService.setEventCallback 的 AIDL 回调，本机 aidl 工具
 * 对跨文件接口引用解析异常，故改用广播。
 */
object VpnEventHub {
    private const val TAG = "hppet-vpn"
    const val ACTION_EVENT = "com.ylk.hppet.vpn.action.EVENT"
    const val EXTRA_JSON = "json"

    private const val MAIN_APP_PACKAGE = "com.ylk.hppet"
    private const val SEND_PERMISSION = "com.ylk.hppet.permission.CONNECT_VPN"

    @Volatile
    private var appContext: Context? = null

    /** 主包通过 IVpnService.setEventCallback 注册的 binder 回调（可选通道）。 */
    @Volatile
    private var binderCallback: IVpnEventCallback? = null

    /** 由 EasyTierVpnService.onCreate 注入应用上下文。 */
    fun attach(context: Context) {
        appContext = context.applicationContext
    }

    /** 注册/清除 binder 事件回调；注册后 send 同时走广播与 binder 两条通道。 */
    fun setCallback(callback: IVpnEventCallback?) {
        binderCallback = callback
    }

    fun send(json: String) {
        val context = appContext ?: return
        runCatching {
            context.sendBroadcast(
                Intent(ACTION_EVENT)
                    .setPackage(MAIN_APP_PACKAGE)
                    .putExtra(EXTRA_JSON, json),
                SEND_PERMISSION,
            )
        }.onFailure { Log.w(TAG, "send event failed", it) }
        binderCallback?.let { cb ->
            runCatching { cb.onEvent(json) }
                .onFailure { Log.w(TAG, "send binder event failed", it) }
        }
    }
}
