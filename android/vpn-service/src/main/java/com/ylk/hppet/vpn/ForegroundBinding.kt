package com.ylk.hppet.vpn

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.Log

/**
 * 前台授权页在服务包内绑定桥，跨包只传 Binder，不在 Intent 中放配置、密钥或内核。
 * 绑定跟随主包进程而非短暂的授权页。主包死亡时释放最后一个绑定，仍由
 * VpnBridgeService.onUnbind 按「服务随应用退出」决定是否停 VPN。
 */
internal class ForegroundBinding(
    private val context: Context,
    private val owner: IBinder,
    private var callback: ((IBinder?, String?) -> Unit)?,
) : ServiceConnection, IBinder.DeathRecipient {
    private val handler = Handler(Looper.getMainLooper())
    private val timeout = Runnable { close("服务组件内部绑定超时") }
    private var closed = false

    fun connect() {
        try {
            owner.linkToDeath(this, 0)
            val intent = Intent(context, VpnBridgeService::class.java)
            if (!context.bindService(intent, this, Context.BIND_AUTO_CREATE)) {
                close("系统拒绝启动 VPN 服务组件内部的桥接服务")
                return
            }
            handler.postDelayed(timeout, 8_000)
        } catch (e: Exception) {
            close("服务组件内部绑定失败：${e.message ?: e.javaClass.simpleName}")
        }
    }

    override fun onServiceConnected(name: ComponentName, service: IBinder) {
        if (closed) return
        handler.removeCallbacks(timeout)
        Log.i("hppet-vpn", "foreground bridge ready")
        val deliver = callback
        callback = null // 绑定存续期间不能持有 Activity
        deliver?.invoke(service, null)
    }

    override fun binderDied() {
        handler.post { close("主应用已退出") }
    }

    override fun onNullBinding(name: ComponentName) = close("桥接服务返回了空连接")
    override fun onBindingDied(name: ComponentName) = close("桥接服务已更新，请重新连接")
    override fun onServiceDisconnected(name: ComponentName) = close("桥接服务已断开")

    fun close(reason: String) {
        if (closed) return
        closed = true
        handler.removeCallbacks(timeout)
        runCatching { owner.unlinkToDeath(this, 0) }
        runCatching { context.unbindService(this) }
        val deliver = callback
        callback = null
        deliver?.invoke(null, reason)
    }
}
