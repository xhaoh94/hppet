package com.ylk.hppet.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.util.Log
import androidx.core.app.NotificationCompat
import com.easytier.jni.EasyTierJNI
import java.net.InetAddress
import com.ylk.hppet.MainActivity
import com.ylk.hppet.R
import org.json.JSONObject

/**
 * 使用 Android VpnService 创建 TUN，并把 fd 交给内置 EasyTier 实例。
 * EasyTier 内核在 VpnPlugin 中先启动，这里只负责网卡生命周期。
 */
class EasyTierVpnService : VpnService() {
    companion object {
        private const val TAG = "hppet-vpn"
        const val CHANNEL_ID = "hppet_vpn"
        const val NOTIFICATION_ID = 6
        const val ACTION_START = "com.ylk.hppet.vpn.START"
        const val ACTION_STOP = "com.ylk.hppet.vpn.STOP"
        private const val EXTRA_PARAMS = "params"

        @Volatile
        var instance: EasyTierVpnService? = null
            private set

        @Volatile
        var lastError: String? = null
            private set

        /** 启动结果回调。允许多个并发启动请求各自等待结果，避免互相覆盖。 */
        private val startCallbacks =
            java.util.concurrent.CopyOnWriteArrayList<(Boolean, String?) -> Unit>()

        fun addStartCallback(callback: (Boolean, String?) -> Unit) {
            startCallbacks.add(callback)
        }

        private fun notifyStartCallbacks(ok: Boolean, message: String?) {
            val pending = startCallbacks.toList()
            startCallbacks.clear()
            pending.forEach { it(ok, message) }
        }

        fun start(context: Context, params: VpnParams) {
            val intent = Intent(context, EasyTierVpnService::class.java).apply {
                action = ACTION_START
                putExtra(EXTRA_PARAMS, params.toJson().toString())
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(intent)
            } else {
                context.startService(intent)
            }
        }

        fun stop(context: Context) {
            val intent = Intent(context, EasyTierVpnService::class.java).apply {
                action = ACTION_STOP
            }
            try {
                context.startService(intent)
            } catch (_: Throwable) {
            }
        }

        fun ensureChannel(context: Context) {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
            val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            if (nm.getNotificationChannel(CHANNEL_ID) != null) return
            val channel = NotificationChannel(
                CHANNEL_ID,
                "组网服务",
                NotificationManager.IMPORTANCE_LOW,
            ).apply {
                description = "hppet 组网运行状态"
                setShowBadge(false)
            }
            nm.createNotificationChannel(channel)
        }

        private val DISALLOWED_APPS = listOf(
            "com.android.phone",
            "com.android.ims",
            "com.android.captiveportallogin",
            "com.android.settings",
            "com.huawei.android.pushagent",
            "com.xiaomi.xmsf",
            "com.heytap.mcs",
            "com.vivo.push",
        )
    }

    private var vpnInterface: ParcelFileDescriptor? = null
    private var running = false
    private var instanceName = ""
    private var currentParams: VpnParams? = null
    fun isRunning(): Boolean = running

    override fun onCreate() {
        super.onCreate()
        instance = this
        ensureChannel(this)
        startForeground(NOTIFICATION_ID, buildNotification("hppet", "正在准备组网…"))
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        Log.d(TAG, "onStartCommand action=${intent?.action}")
        when (intent?.action) {
            ACTION_STOP -> {
                stopVpn(deleteInstance = false)
                return Service.START_NOT_STICKY
            }
            ACTION_START -> {
                val raw = intent.getStringExtra(EXTRA_PARAMS)
                if (raw.isNullOrBlank()) {
                    stopVpn(deleteInstance = false)
                    return Service.START_NOT_STICKY
                }
                try {
                    val params = VpnParams.fromJson(JSONObject(raw))
                    // 重复的启动请求（例如并发初始化）且参数完全一致时，不重建 TUN 与内核实例
                    if (running && instanceName == params.instanceName && currentParams == params) {
                        notifyStart(true, null)
                    } else {
                        startVpn(params)
                    }
                } catch (t: Throwable) {
                    fail("解析 VPN 参数失败: ${t.message}")
                }
            }
            else -> {
                if (!running) stopSelf()
            }
        }
        return Service.START_STICKY
    }

    private fun startVpn(params: VpnParams) {
        synchronized(this) {
            if (running) {
                stopVpnLocked(deleteInstance = false)
            }
            instanceName = params.instanceName
            currentParams = params
            try {
                val builder = Builder()
                builder.setSession("hppet - ${params.instanceName}")
                builder.setMtu(params.mtu)

                params.ipv4s.forEach { addAddress(builder, it) }
                params.ipv6s.forEach { addAddress(builder, it) }

                // 虚拟 IP 所在的网段必须显式加入 VPN 路由。
                // addAddress 只会把地址配到 TUN 上（并放行该地址族），并不会生成
                // 让应用流量进入 TUN 的路由；缺了这条路由时，即使 EasyTier 已和
                // 对端建立 p2p，访问 10.x.x.x 的虚拟 IP 仍会走物理网络而超时。
                val routeSet = linkedSetOf<String>()
                params.routes.map { it.trim() }.filter { it.isNotEmpty() }.forEach { routeSet.add(it) }
                (params.ipv4s + params.ipv6s).forEach { cidr ->
                    networkCidr(cidr)?.let { routeSet.add(it) }
                }
                routeSet.forEach { addRoute(builder, it) }
                params.dnsServers.forEach { dns ->
                    runCatching { builder.addDnsServer(dns) }
                }

                runCatching { builder.addDisallowedApplication(packageName) }
                for (app in DISALLOWED_APPS) {
                    runCatching { builder.addDisallowedApplication(app) }
                }

                Log.d(TAG, "establishing TUN ipv4=${params.ipv4s} routes=${routeSet.toList()}")
                val pfd = builder.establish()
                    ?: throw IllegalStateException("建立 TUN 网卡失败，可能 VPN 权限未授权")

                vpnInterface = pfd
                Log.d(TAG, "TUN established fd=${pfd.fd}")
                val ret = EasyTierJNI.setTunFd(params.instanceName, pfd.fd)
                if (ret != 0) {
                    val error = EasyTierJNI.getLastError() ?: "未知错误"
                    throw IllegalStateException("绑定 TUN 到 EasyTier 失败: $error")
                }

                running = true
                lastError = null
                startForeground(
                    NOTIFICATION_ID,
                    buildNotification(params.title, params.text),
                )
                notifyStart(true, null)
            } catch (t: Throwable) {
                fail("${t.message ?: t.javaClass.simpleName}")
            }
        }
    }

    private fun stopVpn(deleteInstance: Boolean) {
        synchronized(this) {
            stopVpnLocked(deleteInstance)
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf()
        }
    }

    private fun stopVpnLocked(deleteInstance: Boolean) {
        running = false
        currentParams = null
        if (instanceName.isNotEmpty()) {
            runCatching { EasyTierJNI.setTunFd(instanceName, 0) }
            if (deleteInstance) {
                runCatching { EasyTierJNI.stopInstance(instanceName) }
            }
        }
        runCatching { vpnInterface?.close() }
        vpnInterface = null
        instanceName = ""
    }

    private fun notifyStart(ok: Boolean, message: String?) {
        notifyStartCallbacks(ok, message)
    }

    private fun fail(message: String) {
        lastError = message
        notifyStart(false, message)
        running = false
        currentParams = null
        runCatching { vpnInterface?.close() }
        vpnInterface = null
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun addAddress(builder: Builder, cidr: String) {
        val (ip, prefix) = parseCidr(cidr)
        builder.addAddress(ip, prefix)
    }

    private fun addRoute(builder: Builder, cidr: String) {
        val (ip, prefix) = parseCidr(cidr)
        builder.addRoute(ip, prefix)
    }

    private fun parseCidr(cidr: String): Pair<String, Int> {
        val text = cidr.trim()
        if (text.isEmpty()) throw IllegalArgumentException("空的 CIDR")
        val parts = text.split("/")
        val ip = parts[0].trim()
        // 与 EasyTier 保持一致：IPv4 不写前缀时按 /24 处理，而不是 /32。
        // 否则 TUN 上只有单个地址，内核却按 /24 组网，两端语义不一致。
        val defaultPrefix = if (ip.contains(':')) 128 else 24
        val prefix = parts.getOrNull(1)?.toIntOrNull() ?: defaultPrefix
        return ip to prefix
    }

    /** 把 10.144.0.1/24 这样的地址换算成网段 10.144.0.0/24，用于 addRoute。 */
    private fun networkCidr(cidr: String): String? = runCatching {
        val (ip, prefix) = parseCidr(cidr)
        val bytes = InetAddress.getByName(ip).address.copyOf()
        val bits = bytes.size * 8
        require(prefix in 0..bits) { "非法前缀：$cidr" }
        val full = prefix / 8
        val rest = prefix % 8
        val mask = if (rest > 0) ((0xff shl (8 - rest)) and 0xff) else 0
        for (i in bytes.indices) {
            bytes[i] = when {
                i < full -> bytes[i]
                i == full && rest > 0 -> (bytes[i].toInt() and mask).toByte()
                else -> 0.toByte()
            }
        }
        "${InetAddress.getByAddress(bytes).hostAddress}/$prefix"
    }.getOrNull()

    private fun buildNotification(title: String, text: String): Notification {
        val intent = Intent(this, MainActivity::class.java).apply {
            action = Intent.ACTION_MAIN
            addCategory(Intent.CATEGORY_LAUNCHER)
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pending = PendingIntent.getActivity(
            this,
            0,
            intent,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setContentTitle(title)
            .setContentText(text)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentIntent(pending)
            .setOngoing(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .build()
    }

    override fun onRevoke() {
        super.onRevoke()
        synchronized(this) {
            val name = instanceName
            running = false
            currentParams = null
            runCatching { vpnInterface?.close() }
            vpnInterface = null
            if (name.isNotEmpty()) {
                runCatching { EasyTierJNI.stopInstance(name) }
            }
            instanceName = ""
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf()
        }
    }

    override fun onDestroy() {
        synchronized(this) {
            // 服务被系统回收时也要删除内核实例，避免下次启动同名实例冲突
            stopVpnLocked(deleteInstance = true)
            instance = null
        }
        super.onDestroy()
    }
}