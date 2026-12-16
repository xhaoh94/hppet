package com.ylk.hppet.vpn

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.util.Log

private const val VPN_BUSY = "当前 VPN 已被占用，请先关闭其他 VPN 再试"
private const val VPN_CHECK_FAILED = "无法确认 VPN 占用状态，请稍后重试"

/** 两个包都可能被分应用规则排除，Android 12 起可以显式订阅不作用于自身 UID 的网络。 */
internal fun vpnNetworkRequest(): NetworkRequest = NetworkRequest.Builder()
    .clearCapabilities()
    .addTransportType(NetworkCapabilities.TRANSPORT_VPN)
    .apply {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) setIncludeOtherUidNetworks(true)
    }.build()

@Suppress("DEPRECATION") // 按操作取一次全网快照，不轮询，也不依赖异步回调的初始状态。
internal fun ConnectivityManager.vpnNetwork(): Network? = allNetworks.firstOrNull { network ->
    getNetworkCapabilities(network)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true
}

/**
 * 只在发起新连接时检查，不用于接管或停止。已授权时 prepare() 本身就可能撤销
 * 其他 VPN，不能拿它探测。分应用代理可能绕过 hppet，不能只看 activeNetwork。
 */
internal fun Context.vpnStartBlockReason(): String? {
    return try {
        val manager = getSystemService(ConnectivityManager::class.java) ?: return VPN_CHECK_FAILED
        if (manager.vpnNetwork() != null) VPN_BUSY else null
    } catch (e: RuntimeException) {
        Log.w("hppet-vpn", "Cannot check VPN occupancy", e)
        VPN_CHECK_FAILED
    }
}
