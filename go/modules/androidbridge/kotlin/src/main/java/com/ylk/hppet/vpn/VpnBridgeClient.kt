package com.ylk.hppet.vpn

import android.app.Activity
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.ApplicationInfo
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.os.Binder
import android.os.Bundle
import android.os.IBinder
import android.util.Log
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/** 主包持有的控制连接。只有旧版服务组件需要跨包 bindService。 */
internal class VpnBridgeClient(private val context: Context) {
    companion object {
        const val PACKAGE = "com.ylk.hppet.vpn"
        const val TAG = "hppet-vpn-plugin"
        val CONNECT = ComponentName(PACKAGE, "$PACKAGE.VpnConnectActivity")
        private val BRIDGE = ComponentName(PACKAGE, "$PACKAGE.VpnBridgeService")
    }

    private val pm = context.packageManager
    val clientToken = Binder()
    private var binding: Binding? = null
    private var service: IVpnService? = null
    private var death: IBinder.DeathRecipient? = null

    /** 每次拿到新的服务 Binder 时触发（绑定成功或前台接管），用于注册事件回调。 */
    @Volatile
    var onBinderReady: ((IVpnService) -> Unit)? = null

    /** 原有 Binder 释放时触发，用于通知服务层断开。 */
    @Volatile
    var onBinderGone: (() -> Unit)? = null

    fun installed(): PackageInfo? = try {
        pm.getPackageInfo(PACKAGE, 0)
    } catch (_: PackageManager.NameNotFoundException) {
        null
    }

    // 仅报告已安装组件的恢复能力，不因旧组件缺少此能力而阻止正常组网。
    fun supportsRecovery(): Boolean = try {
        pm.getApplicationInfo(PACKAGE, PackageManager.GET_META_DATA).metaData
            ?.getBoolean("com.ylk.hppet.vpn.AUTO_RECOVERY") == true
    } catch (_: PackageManager.NameNotFoundException) {
        false
    }

    fun supportsForegroundConnect(): Boolean = try {
        pm.getActivityInfo(CONNECT, 0)
        true
    } catch (_: PackageManager.NameNotFoundException) {
        false
    }

    fun validate(info: PackageInfo?) {
        checkNotNull(info) { "VPN 服务组件未安装，请先在设置中安装服务组件" }
        val app = checkNotNull(info.applicationInfo) { "无法读取 VPN 服务组件信息" }
        check(app.enabled) { "VPN 服务组件已停用，请在系统应用管理中启用 hppet VPN 服务" }
        check(app.flags and ApplicationInfo.FLAG_SUSPENDED == 0) { "VPN 服务组件已被系统暂停，请先解除应用限制" }
        when (pm.checkSignatures(context.packageName, PACKAGE)) {
            PackageManager.SIGNATURE_MATCH -> Unit
            PackageManager.SIGNATURE_UNKNOWN_PACKAGE -> error("无法验证 VPN 服务组件签名，请检查系统应用可见性")
            else -> error("VPN 服务组件签名与当前应用不一致，请在设置中卸载服务组件后重新安装")
        }
    }

    /** 每次绑定独立的回调和信号，旧进程的延迟回调不能唤醒或清除新连接。 */
    private inner class Binding : ServiceConnection {
        val ready = CountDownLatch(1)
        var failure: String? = null

        override fun onServiceConnected(name: ComponentName, binder: IBinder) {
            synchronized(this@VpnBridgeClient) {
                if (binding !== this) return
                service = IVpnService.Stub.asInterface(binder)
                ready.countDown()
                Log.i(TAG, "bridge connected")
                onBinderReady?.invoke(service!!)
            }
        }

        private fun failed(reason: String) {
            synchronized(this@VpnBridgeClient) {
                if (binding !== this) return
                Log.w(TAG, reason)
                release(reason)
            }
        }

        override fun onServiceDisconnected(name: ComponentName) = failed("VPN 服务组件进程已断开")
        override fun onBindingDied(name: ComponentName) = failed("VPN 服务组件已更新，原绑定已失效")
        override fun onNullBinding(name: ComponentName) = failed("VPN 服务组件拒绝绑定（空连接）")
    }

    @Synchronized
    fun release(reason: String = "VPN 服务绑定已释放") {
        val hadBinder = service != null
        death?.let { listener -> runCatching { service?.asBinder()?.unlinkToDeath(listener, 0) } }
        death = null
        service = null
        if (hadBinder) onBinderGone?.invoke()
        val old = binding ?: return
        binding = null
        old.failure = reason
        old.ready.countDown()
        // disconnected、bindingDied 和 bindService 返回 false 都必须释放旧的 ServiceConnection。
        runCatching { context.unbindService(old) }
    }

    @Synchronized
    fun current(): IVpnService? {
        val live = service ?: return null
        if (live.asBinder().isBinderAlive) return live
        release("VPN 服务组件进程已退出")
        return null
    }

    @Synchronized
    fun acceptForeground(binder: IBinder) {
        release()
        val listener = IBinder.DeathRecipient {
            synchronized(this) {
                if (service?.asBinder() === binder) release("VPN 服务组件进程已退出")
            }
        }
        binder.linkToDeath(listener, 0)
        death = listener
        service = IVpnService.Stub.asInterface(binder)
        Log.i(TAG, "foreground bridge connected")
        onBinderReady?.invoke(service!!)
    }

    /** 应用重新打开时尝试接管，不唤醒刚安装或已被用户强停的组件。 */
    fun restore() {
        val info = installed() ?: return
        if (info.applicationInfo?.flags?.and(ApplicationInfo.FLAG_STOPPED) != 0) return
        validate(info)
        if (!supportsForegroundConnect()) {
            bind(1_500, passive = true)
            return
        }

        contactRunningProcess(attach = true)
    }

    // 冻结状态下的同步 Binder 调用会被 Android 直接拒绝并杀掉进程。
    // 切换内核前先通过同一签名广播唤醒已有进程，不重复创建绑定。
    fun prepareRestart() {
        if (current() != null && supportsForegroundConnect()) {
            check(contactRunningProcess(attach = false) || current() == null) { "系统未唤醒 VPN 服务组件，请稍后重试" }
        }
    }

    /** 唤醒可能被系统冻结的服务组件进程；返回是否收到回应。 */
    fun wakeUp(): Boolean = contactRunningProcess(attach = false)

    private fun contactRunningProcess(attach: Boolean): Boolean {
        val done = CountDownLatch(1)
        var available = false
        val request = Intent("com.ylk.hppet.vpn.action.REATTACH")
            .setPackage(PACKAGE)
            .addFlags(Intent.FLAG_RECEIVER_REGISTERED_ONLY or Intent.FLAG_RECEIVER_FOREGROUND)
        if (attach) request.putExtras(Bundle().apply { putBinder("client", clientToken) })
        val reply = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                try {
                    available = resultCode == Activity.RESULT_OK
                    if (!attach || !available) return
                    val binder = getResultExtras(false)?.getBinder("bridge") ?: return
                    synchronized(this@VpnBridgeClient) {
                        if (current() == null) acceptForeground(binder)
                    }
                } catch (e: android.os.RemoteException) {
                    Log.w(TAG, "VPN process exited during reattach", e)
                } finally {
                    done.countDown()
                }
            }
        }
        context.sendOrderedBroadcast(request, "$PACKAGE.permission.BIND_VPN_BRIDGE", reply, null, 0, null, null)
        return done.await(1_500, TimeUnit.MILLISECONDS) && available
    }

    /** 只在工作线程等待，不持锁等待回调。状态查询只读 current()。 */
    fun bind(timeoutMs: Long = 8_000, passive: Boolean = false): IVpnService? {
        val attempt = synchronized(this) {
            current()?.let { return it }
            binding ?: Binding().also { next ->
                binding = next
                try {
                    val intent = Intent().setComponent(BRIDGE)
                    if (!context.bindService(intent, next, Context.BIND_AUTO_CREATE)) {
                        error("系统拒绝绑定 VPN 服务组件，请在设置中重装服务组件（bindService=false）")
                    }
                } catch (e: Exception) {
                    release()
                    if (e is SecurityException) {
                        throw IllegalStateException("系统拒绝 VPN 跨应用绑定权限，请重装服务组件并检查关联启动权限", e)
                    }
                    throw e
                }
            }
        }
        val signalled = attempt.ready.await(timeoutMs, TimeUnit.MILLISECONDS)
        synchronized(this) {
            current()?.let { return it }
            // 首次只读接管超时不拆掉仍在冷启动的服务，迟到的有效回调仍可用。
            if (!signalled && passive) return null
            if (binding === attempt) release("等待 VPN 服务组件绑定超时，请检查系统是否允许关联启动")
            error(attempt.failure ?: "VPN 服务组件已断开")
        }
    }
}
