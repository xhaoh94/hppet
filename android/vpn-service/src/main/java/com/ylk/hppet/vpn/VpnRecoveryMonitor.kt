package com.ylk.hppet.vpn

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.Process

/**
 * 一次组网会话一个监听器。先记住组网期间的网络，再等撤销后新出现的 VPN 消失。
 * onRevoke 也可能是系统设置中的手动断开，不能单凭这一个信号重新申请 VPN。
 */
internal class VpnRecoveryMonitor(
    context: Context,
    private val finished: (VpnRecoveryMonitor, Boolean) -> Unit,
) : ConnectivityManager.NetworkCallback() {
    private val manager = checkNotNull(context.getSystemService(ConnectivityManager::class.java))
    private val handler = Handler(Looper.getMainLooper())
    private val original = mutableSetOf<Network>()
    private val replacements = mutableSetOf<Network>()
    @Volatile private var revoked = false
    @Volatile private var closed = false
    private var observedTakeover = false

    // 系统关闭 VPN、撤销授权或其他应用未能建立 VPN：只放弃等待，不推测接管成功。
    private val noTakeover = Runnable { if (!closed && !observedTakeover) finished(this, false) }
    // 对端重建 TUN 时会先 lost 再 available；新网络出现即取消本次释放事件。
    private val released = Runnable {
        if (!closed && observedTakeover && replacements.isEmpty()) finished(this, true)
    }

    fun start() {
        manager.registerNetworkCallback(vpnNetworkRequest(), this, handler)
    }

    fun onRevoked() {
        revoked = true
        handler.postDelayed(noTakeover, 15_000)
    }

    override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
        if (closed) return
        if (!revoked || (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R && caps.ownerUid == Process.myUid())) {
            original.add(network)
            return
        }
        if (network in original || !replacements.add(network)) return
        observedTakeover = true
        handler.removeCallbacks(noTakeover)
        handler.removeCallbacks(released)
    }

    override fun onLost(network: Network) {
        original.remove(network)
        if (closed || !replacements.remove(network) || replacements.isNotEmpty()) return
        handler.postDelayed(released, 1_500)
    }

    fun close() {
        closed = true
        handler.removeCallbacks(noTakeover)
        handler.removeCallbacks(released)
        runCatching { manager.unregisterNetworkCallback(this) }
    }
}
