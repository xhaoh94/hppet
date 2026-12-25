package com.ylk.hppet.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.IBinder
import android.os.ParcelFileDescriptor
import android.os.ResultReceiver
import android.os.SystemClock
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.content.IntentCompat
import com.easytier.jni.EasyTierJNI
import java.io.File
import java.net.InetAddress
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Semaphore
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import org.json.JSONArray
import org.json.JSONObject

/**
 * 独立服务包持有 TUN，并且只加载主包传入的用户所选 EasyTier 内核。
 * 主包退出由控制 Binder 处理，完整卸载由 MainAppRemovedReceiver 处理。
 */
class EasyTierVpnService : VpnService() {
    companion object {
        private const val TAG = "hppet-vpn"
        const val CHANNEL_ID = "hppet_vpn"
        const val NOTIFICATION_ID = 6
        private const val RECOVERY_NOTICE_ID = 7
        const val ACTION_PREPARE = "com.ylk.hppet.vpn.PREPARE"
        const val EXTRA_READY = "com.ylk.hppet.vpn.READY"
        const val ACTION_STOP = "com.ylk.hppet.vpn.STOP"
        private const val MAIN_APP_PACKAGE = "com.ylk.hppet"
        private const val EVENT_COALESCE_MS = 150L

        @Volatile
        var instance: EasyTierVpnService? = null
            private set

        @Volatile
        var lastError: String? = null
            private set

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

        /** 启动失败等场景下，从主进程请求停止服务。 */
        fun requestStop(context: Context) {
            runCatching {
                context.startService(
                    Intent(context, EasyTierVpnService::class.java).apply {
                        action = ACTION_STOP
                    },
                )
            }
        }

        // The viewer and receiver share the main app UID and need the EasyTier routes.
        // Only the VPN service itself is excluded via packageName below.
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

    private val startLock = Any()
    private val monitorToken = AtomicInteger(0)

    @Volatile
    private var startThread: Thread? = null

    @Volatile
    private var routeMonitor: Thread? = null

    @Volatile
    private var followAppExit = false

    /** 原生事件唤醒路由监测，旧会话迟到的回调不能改变新会话。 */
    private val routeSignal = Semaphore(0)
    private val eventGeneration = AtomicInteger(0)
    private val tunRevision = AtomicInteger(0)

    private var vpnInterface: ParcelFileDescriptor? = null
    @Volatile private var running = false
    @Volatile private var instanceName = ""
    @Volatile private var currentParams: VpnParams? = null
    private var currentRoutes: List<String> = emptyList()

    // 仅为本次会话保留用户传入的配置和内核路径；不会保存到磁盘或放入通知。
    private var sessionArgs: ServiceStartArgs? = null
    private var monitor: VpnRecoveryMonitor? = null
    @Volatile private var recovery = ""
    /** 最近一次已应用的前台通知内容与权限状态，避免重复 startForeground。 */
    @Volatile
    private var foregroundNotificationKey: String? = null

    /** 最近一次检查通知权限的时间，避免每次状态查询都检查一遍。 */
    @Volatile
    private var notificationCheckedAt: Long = 0
    @Volatile
    private var notificationCheckedRunning: Boolean? = null

    fun isRunning(): Boolean = running
    fun hasSession(): Boolean = running || recovery.isNotEmpty()

    private fun sendStateChanged(recoveryFailed: Boolean = false) {
        val change = Intent("com.ylk.hppet.vpn.action.STATE_CHANGED")
            .setPackage(MAIN_APP_PACKAGE)
            .putExtra("recoveryFailed", recoveryFailed)
        sendBroadcast(change, "com.ylk.hppet.permission.CONNECT_VPN")
        // 主包注册了事件回调时同步推一条，替代它的 2 秒状态轮询。
        VpnEventHub.send(eventSnapshotJson("state_changed"))
    }

    /** 组装一条推给主包的事件 JSON，附带当前会话快照与可选的事件载荷。 */
    private fun eventSnapshotJson(type: String, payloadJson: String = ""): String = synchronized(this) {
        org.json.JSONObject().apply {
            put("type", type)
            put("running", running)
            put("ipv4", currentParams?.ipv4s?.firstOrNull() ?: "")
            put("instanceName", sessionArgs?.instanceName ?: instanceName)
            put("recovery", recovery)
            put("error", lastError ?: "")
            if (payloadJson.isNotEmpty() && payloadJson != "{}") {
                runCatching { put("payload", org.json.JSONObject(payloadJson)) }
            }
        }.toString()
    }

    /** 当前已生效的 TUN 路由（含自动补上的虚拟网段） */
    fun activeRoutes(): List<String> = synchronized(this) { currentRoutes }

    override fun onCreate() {
        super.onCreate()
        instance = this
        VpnEventHub.attach(this)
        ensureChannel(this)
        // 不在 onCreate 里 startForeground：主进程绑定服务只是为了查询状态，
        // 没连接时不应该弹出常驻通知。
    }

    internal fun setFollowAppExit(value: Boolean) {
        followAppExit = value
    }

    internal fun followsAppExit(): Boolean = followAppExit

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        Log.d(TAG, "onStartCommand action=${intent?.action}")
        when (intent?.action) {
            ACTION_PREPARE -> {
                // VpnPlugin 在 Binder 启动前会先 startForegroundService，
                // 这里必须立刻进入前台，满足 Android 的 5 秒限制。
                showForegroundNotification("hppet", "正在准备组网…")
                IntentCompat.getParcelableExtra(intent, EXTRA_READY, ResultReceiver::class.java)
                    ?.send(0, null)
            }
            ACTION_STOP -> stopVpn(deleteInstance = true)
            else -> if (!hasSession()) stopSelf()
        }
        return Service.START_NOT_STICKY
    }

    override fun onTaskRemoved(rootIntent: Intent?) {
        // 服务包没有最近任务卡片，生命周期由主 App 的 Binder 绑定决定。
        Log.i(TAG, "onTaskRemoved ignored; lifecycle is controlled by main app binder")
        super.onTaskRemoved(rootIntent)
    }

    /**
     * Binder 线程同步等待启动结果。DHCP 等待最长 30 秒，
     * 这里给 35 秒兜底，避免 UI 一直转圈。
     */
    internal fun startFromBinder(argsJson: String, followAppExit: Boolean): String {
        val args = try {
            ServiceStartArgs.fromJson(JSONObject(argsJson))
        } catch (t: Throwable) {
            return errorJson("解析 VPN 参数失败：${t.message}")
        }

        // 锁只保护状态读写；等待启动结果放到锁外，否则第二个连接请求要排队 35 秒。
        val (thread, latch, result) = synchronized(startLock) {
            if (recovery.isNotEmpty()) return errorJson("请先取消正在等待的组网恢复")
            if (startThread != null) return errorJson("正在启动中，请稍候")
            this.followAppExit = followAppExit
            if (running && instanceName == args.instanceName && currentParams != null) {
                return successJson(currentParams?.ipv4s?.firstOrNull().orEmpty())
            }

            showForegroundNotification(args.title, "正在准备组网…")

            val latch = CountDownLatch(1)
            val result = AtomicReference<String?>(null)
            val thread = Thread {
                val value = try {
                    doStart(args)
                } catch (t: Throwable) {
                    val message = when (t) {
                        is InterruptedException -> "连接已取消"
                        else -> t.message ?: t.javaClass.simpleName
                    }
                    synchronized(this) {
                        if (startThread === Thread.currentThread()) fail(message)
                    }
                    errorJson(message)
                }
                result.set(value)
                latch.countDown()
            }
            thread.isDaemon = true
            thread.name = "hppet-start"
            startThread = thread
            thread.start()
            Triple(thread, latch, result)
        }

        val finished = try {
            latch.await(35, TimeUnit.SECONDS)
        } catch (_: InterruptedException) {
            thread.interrupt()
            false
        }
        synchronized(this) {
            if (startThread === thread) {
                if (!finished) {
                    thread.interrupt()
                    fail("启动超时")
                }
                startThread = null
            }
        }
        if (!finished) return errorJson("启动超时")
        return result.get() ?: errorJson("启动失败")
    }

    private fun doStart(args: ServiceStartArgs): String {
        synchronized(this) {
            if (startThread !== Thread.currentThread()) return errorJson("连接已取消")
            stopRouteMonitor()
            if (running) stopVpnLocked(deleteInstance = true)
            instanceName = args.instanceName
            lastError = null
        }

        try {
            ensureKernelLoaded(args.kernelPath)
            if (EasyTierJNI.parseConfig(args.config) != 0) {
                throw RuntimeException(EasyTierJNI.getLastError() ?: "配置解析失败")
            }
            if (EasyTierJNI.runNetworkInstance(args.config) != 0) {
                throw RuntimeException(EasyTierJNI.getLastError() ?: "EasyTier 启动失败")
            }
            val eventsEnabled = synchronized(this) {
                if (startThread !== Thread.currentThread()) {
                    // 取消可能发生在 JNI 创建实例期间，不能覆盖下一会话的订阅。
                    if (instanceName != args.instanceName) runCatching { EasyTierJNI.stopInstance(args.instanceName) }
                    return errorJson("连接已取消")
                }
                enableInstanceEvents(args.instanceName)
            }

            var ipv4 = args.ipv4.orEmpty()
            var initialProxyRoutes: List<String> = emptyList()
            if (ipv4.isEmpty()) {
                VpnEventHub.send(eventSnapshotJson("dhcp_waiting"))
                val (resolvedIpv4, proxyRoutes) =
                    waitForNetwork(args.instanceName, args.waitForIpMs, eventsEnabled)
                ipv4 = resolvedIpv4.ifEmpty {
                    throw RuntimeException("等待虚拟 IP 超时，请检查组网或在配置中设置固定虚拟 IP")
                }
                initialProxyRoutes = proxyRoutes
            }

            val routes = (args.routes + initialProxyRoutes)
                .map { it.trim() }
                .filter { it.isNotEmpty() }
                .distinct()

            val params = VpnParams(
                instanceName = args.instanceName,
                ipv4s = listOf(ipv4),
                ipv6s = listOfNotNull(args.ipv6?.trim()?.takeIf { it.isNotEmpty() }),
                routes = routes,
                dnsServers = args.dns,
                mtu = args.mtu,
                title = args.title,
                text = args.text,
            )

            synchronized(this) {
                if (startThread !== Thread.currentThread() || Thread.currentThread().isInterrupted) {
                    throw InterruptedException()
                }
                currentParams = params
                establishLocked(params)
                sessionArgs = args
                val restored = recovery.isNotEmpty()
                recovery = ""
                // 每次成功建立会话才监听 VPN 接管。初次连接遇到占用不会进入等待。
                monitor?.close()
                monitor = runCatching {
                    VpnRecoveryMonitor(this, ::onRecoveryEvent).also { it.start() }
                }.onFailure { Log.w(TAG, "Cannot monitor VPN handover", it) }.getOrNull()
                showForegroundNotification(args.title, args.text)
                getSystemService(NotificationManager::class.java)?.cancel(RECOVERY_NOTICE_ID)
                startRouteMonitor(args.instanceName, args.routes, eventsEnabled)
                // 启动成功必须推状态：主包事件驱动模式下没有 2 秒轮询兜底。
                sendStateChanged()
            }
            return successJson(ipv4)
        } catch (t: Throwable) {
            val message = when (t) {
                is InterruptedException -> "连接已取消"
                else -> t.message ?: t.javaClass.simpleName
            }
            // 已取消的旧线程不能再清掉新会话、通知或正在等待的另一个 VPN。
            synchronized(this) {
                if (startThread === Thread.currentThread()) fail(message)
            }
            return errorJson(message)
        }
    }

    private data class NetworkSnapshot(
        val ipv4: String,
        val proxyRoutes: List<String>,
    )

    /** 等待 DHCP 通告。仅在启动期间有限复核快照，以容忍事件丢失和旧内核。 */
    private fun waitForNetwork(
        instanceName: String,
        timeoutMs: Long,
        eventsEnabled: Boolean,
    ): Pair<String, List<String>> {
        val deadline = SystemClock.elapsedRealtime() + timeoutMs.coerceIn(1_000, 30_000)
        var ipv4 = ""
        var proxyRoutes: List<String> = emptyList()

        fun refreshSnapshot() {
            val revision = tunRevision.get()
            val snapshot = collectSnapshot(instanceName)?.takeIf { revision == tunRevision.get() }
            ipv4 = snapshot?.ipv4.orEmpty()
            proxyRoutes = snapshot?.proxyRoutes.orEmpty()
        }

        routeSignal.drainPermits()
        refreshSnapshot()
        if (ipv4.isNotEmpty() && proxyRoutes.isNotEmpty()) return ipv4 to proxyRoutes
        var ipReadyAt = if (ipv4.isNotEmpty()) SystemClock.elapsedRealtime() + 1_500 else 0L
        while (true) {
            val now = SystemClock.elapsedRealtime()
            if (now >= deadline) break
            if (ipReadyAt > 0 && now >= ipReadyAt) break
            val waitUntil = if (ipReadyAt > 0) minOf(ipReadyAt, deadline) else deadline
            routeSignal.tryAcquire(
                minOf(waitUntil - now, if (eventsEnabled) 2_000L else 500L),
                TimeUnit.MILLISECONDS,
            )
            routeSignal.drainPermits()
            refreshSnapshot()
            if (ipv4.isEmpty()) {
                ipReadyAt = 0L
            } else if (ipReadyAt == 0L) {
                ipReadyAt = SystemClock.elapsedRealtime() + 1_500
            }
            if (ipv4.isNotEmpty() && proxyRoutes.isNotEmpty()) break
        }
        return ipv4 to proxyRoutes
    }

    private fun collectSnapshot(instanceName: String): NetworkSnapshot? {
        val raw = runCatching { EasyTierJNI.collectNetworkInfos(64) }.getOrNull()
            ?: return null
        return runCatching {
            val root = JSONObject(raw)
            val map = root.optJSONObject("map") ?: root
            val info = map.optJSONObject(instanceName) ?: return null
            val node = info.optJSONObject("my_node_info") ?: return null
            val v4 = node.optJSONObject("virtual_ipv4")
            val addr = v4?.optJSONObject("address")?.optLong("addr", 0L)
                ?: v4?.optLong("addr", 0L)
                ?: 0L
            val prefix = v4?.optInt("network_length", 24) ?: 24
            val ipv4 = if (addr == 0L) "" else "${formatIpv4(addr)}/$prefix"

            val proxyRoutes = linkedSetOf<String>()
            val pairs = info.optJSONArray("peer_route_pairs")
            if (pairs != null) {
                for (i in 0 until pairs.length()) {
                    val route = pairs.optJSONObject(i)?.optJSONObject("route") ?: continue
                    val cidrs = route.optJSONArray("proxy_cidrs") ?: continue
                    for (j in 0 until cidrs.length()) {
                        val cidr = cidrs.optString(j, "").trim()
                        if (cidr.isNotEmpty()) proxyRoutes.add(cidr)
                    }
                }
            }
            NetworkSnapshot(ipv4, proxyRoutes.toList())
        }.getOrNull()
    }

    private fun formatIpv4(addr: Long): String = listOf(
        (addr shr 24) and 0xff,
        (addr shr 16) and 0xff,
        (addr shr 8) and 0xff,
        addr and 0xff,
    ).joinToString(".")

    /**
     * 启动原生事件订阅。返回 true 表示事件可用，运行期不再轮询；
     * 旧内核没有这两个 JNI 方法，runCatching 失败后回退到轮询。
     */
    private fun enableInstanceEvents(instanceName: String): Boolean {
        val generation = eventGeneration.incrementAndGet()
        val callback = object : EasyTierJNI.InstanceEventCallback {
            override fun onEvent(eventInstanceName: String, event: String) {
                handleInstanceEvent(generation, eventInstanceName, event, "")
            }

            override fun onEvent(eventInstanceName: String, event: String, payloadJson: String) {
                handleInstanceEvent(generation, eventInstanceName, event, payloadJson)
            }
        }
        val setResult = runCatching {
            EasyTierJNI.setInstanceEventCallback(callback)
        }.getOrDefault(-1)
        if (setResult != 0) {
            Log.i(TAG, "instance event callback unavailable, fallback to polling")
            return false
        }
        val subscribeResult = runCatching {
            EasyTierJNI.subscribeInstanceEvents(instanceName)
        }.getOrDefault(-1)
        if (subscribeResult != 0) {
            runCatching { EasyTierJNI.setInstanceEventCallback(null) }
            Log.w(TAG, "subscribe instance events failed: $instanceName")
            return false
        }
        Log.i(TAG, "instance events enabled: $instanceName")
        return true
    }

    /** 内核实例事件统一入口：释放路由信号并带载荷转发给主包。 */
    private fun handleInstanceEvent(
        generation: Int,
        eventInstanceName: String,
        event: String,
        payloadJson: String,
    ) {
        val json = synchronized(this) {
            if (generation != eventGeneration.get() || eventInstanceName != instanceName) return
            when (event) {
                "dhcp_ip_conflicted", "dhcp_ip_changed", "event_lagged" -> {
                    // ET 在应用 DHCP 变更前会卸下 TUN，即使恢复成原地址也需要重新绑定。
                    tunRevision.incrementAndGet()
                    routeSignal.release()
                }
                "proxy_cidrs_updated" -> routeSignal.release()
            }
            eventSnapshotJson(event, payloadJson)
        }
        VpnEventHub.send(json)
    }

    /** 事件驱动更新，读取失败或 DHCP 暂失地址时重试。旧内核只应用启动快照。 */
    private fun startRouteMonitor(
        instanceName: String,
        baseRoutes: List<String>,
        eventsAvailable: Boolean,
    ) {
        stopRouteMonitor()
        val token = monitorToken.incrementAndGet()
        val initialRevision = tunRevision.get()
        val thread = Thread {
            var installedRevision = initialRevision
            var retries = 0
            // 先消费已有信号，再读取快照，保留读取过程中产生的下一次通知。
            while (!Thread.currentThread().isInterrupted && token == monitorToken.get()) {
                routeSignal.drainPermits()
                val revision = tunRevision.get()
                val snapshot = collectSnapshot(instanceName)
                synchronized(this) {
                    if (!running || token != monitorToken.get() || this.instanceName != instanceName) {
                        return@Thread
                    }
                    if (snapshot != null && snapshot.ipv4.isNotEmpty() && revision == tunRevision.get()) {
                        updateRoutes(
                            (baseRoutes + snapshot.proxyRoutes).distinct(),
                            snapshot.ipv4,
                            reattach = revision != installedRevision,
                        )
                        installedRevision = revision
                        retries = 0
                    } else {
                        // 快照不可读或冲突后尚未分配新地址，不能把空快照当成路由撤销。
                        retries++
                    }
                }
                if (!eventsAvailable || token != monitorToken.get()) return@Thread
                try {
                    if (retries in 1..3 || installedRevision != tunRevision.get()) {
                        routeSignal.tryAcquire(if (retries <= 3) 1L else 5L, TimeUnit.SECONDS)
                    } else {
                        routeSignal.acquire()
                    }
                    Thread.sleep(EVENT_COALESCE_MS)
                } catch (_: InterruptedException) {
                    break
                }
            }
        }
        thread.isDaemon = true
        thread.name = "hppet-route-monitor"
        routeMonitor = thread
        thread.start()
    }

    private fun stopRouteMonitor() {
        monitorToken.incrementAndGet()
        routeMonitor?.interrupt()
        routeMonitor = null
    }

    @Synchronized
    internal fun statusJson(): String {
        // 首次连接时通知权限弹窗可能比 startForeground 晚授予；
        // 只在运行状态变化或每 60 秒补发一次，避免每次状态查询都检查权限。
        val runningChanged = notificationCheckedRunning != running
        val now = SystemClock.elapsedRealtime()
        if (running && (runningChanged || now - notificationCheckedAt >= 60_000)) {
            notificationCheckedRunning = running
            notificationCheckedAt = now
            if (hasNotificationPermission()) {
                runCatching {
                    showForegroundNotification(
                        currentParams?.title ?: "hppet",
                        currentParams?.text ?: "组网运行中",
                    )
                }
            }
        }
        return JSONObject().apply {
            put("running", running)
            put("error", lastError ?: "")
            put("instanceName", sessionArgs?.instanceName ?: instanceName)
            put("recovery", recovery)
            put("ipv4", currentParams?.ipv4s?.firstOrNull() ?: "")
            put("followAppExit", followAppExit)
        }.toString()
    }

    private fun showForegroundNotification(title: String, text: String) {
        val key = "$title\u0000$text\u0000${hasNotificationPermission()}"
        if (key == foregroundNotificationKey) return
        startForeground(NOTIFICATION_ID, buildNotification(title, text))
        foregroundNotificationKey = key
    }

    private fun clearForegroundNotification() {
        runCatching { stopForeground(STOP_FOREGROUND_REMOVE) }
        foregroundNotificationKey = null
    }

    private fun hasNotificationPermission(): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
            checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) ==
            PackageManager.PERMISSION_GRANTED

    internal fun networkInfoJson(): String {
        if (!EasyTierJNI.isLoaded()) return "{}"
        return runCatching { EasyTierJNI.collectNetworkInfos(64) ?: "{}" }
            .getOrDefault("{}")
    }

    private fun successJson(ipv4: String): String = JSONObject().apply {
        put("ok", true)
        put("ipv4", ipv4)
    }.toString()

    private fun errorJson(message: String): String = JSONObject().apply {
        put("ok", false)
        put("error", message)
        put("ipv4", message)
    }.toString()

    private fun startVpn(params: VpnParams) {
        synchronized(this) {
            if (running) {
                stopVpnLocked(deleteInstance = false)
            }
            instanceName = params.instanceName
            currentParams = params
            try {
                establishLocked(params)
                showForegroundNotification(params.title, params.text)
            } catch (t: Throwable) {
                fail("${t.message ?: t.javaClass.simpleName}")
            }
        }
    }

    /** 建立 TUN 并绑定到 EasyTier，调用方需持有实例锁。 */
    private fun establishLocked(params: VpnParams) {
        val builder = Builder()
        builder.setSession("hppet - ${params.instanceName}")
        builder.setMtu(params.mtu)

        params.ipv4s.forEach { addAddress(builder, it) }
        params.ipv6s.forEach { addAddress(builder, it) }

        // 虚拟 IP 所在的网段必须显式加入 VPN 路由。
        // addAddress 只会把地址配到 TUN 上（并放行该地址族），并不会生成
        // 让应用流量进入 TUN 的路由；缺了这条路由时，即使 EasyTier 已和
        // 对端建立 p2p，访问 10.x.x.x 的虚拟 IP 仍会走物理网络而超时。
        val routeSet = buildRouteSet(params)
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

        currentRoutes = routeSet.toList()
        running = true
        lastError = null
    }

    private fun buildRouteSet(params: VpnParams): LinkedHashSet<String> {
        val routeSet = linkedSetOf<String>()
        val hasIpv6 = params.ipv6s.isNotEmpty()
        params.routes
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            // TUN 没有 IPv6 地址时不添加 IPv6 路由，避免只走 IPv4 的 TUN 被无效路由干扰
            .filter { hasIpv6 || !it.contains(':') }
            .forEach { routeSet.add(it) }
        (params.ipv4s + params.ipv6s).forEach { cidr ->
            networkCidr(cidr)?.let { routeSet.add(it) }
        }
        return routeSet
    }

    /**
     * 运行期更新路由。VpnService 不支持动态 addRoute，
     * 只能在路由变化时重建 TUN 并重新 setTunFd。
     */
    fun updateRoutes(routes: List<String>, ipv4: String? = null, reattach: Boolean = false) {
        synchronized(this) {
            if (!running) return
            val params = currentParams ?: return
            val merged = routes
                .map { it.trim() }
                .filter { it.isNotEmpty() }
                .distinct()
            val nextIpv4s = ipv4
                ?.trim()
                ?.takeIf { it.isNotEmpty() }
                ?.let { listOf(it) }
                ?: params.ipv4s
            val next = params.copy(routes = merged, ipv4s = nextIpv4s)
            val nextRoutes = buildRouteSet(next)
            if (
                nextRoutes.toSet() == currentRoutes.toSet() &&
                sameAddress(next.ipv4s, params.ipv4s)
            ) {
                if (!reattach) return
                // ET 只借用 fd。地址和路由不变时，复用系统 VPN 网卡，避免系统再次切网。
                val rebound = runCatching {
                    val pfd = vpnInterface ?: return@runCatching false
                    pfd.fileDescriptor.valid() && EasyTierJNI.setTunFd(instanceName, pfd.fd) == 0
                }.getOrDefault(false)
                if (rebound) return
            }

            Log.d(TAG, "updating VPN routes -> ${nextRoutes.toList()}")
            runCatching { vpnInterface?.close() }
            vpnInterface = null
            if (instanceName.isNotEmpty()) {
                runCatching { EasyTierJNI.setTunFd(instanceName, 0) }
            }
            currentParams = next
            val ipv4Changed = !sameAddress(next.ipv4s, params.ipv4s)
            try {
                establishLocked(next)
                showForegroundNotification(next.title, next.text)
                if (ipv4Changed) sendStateChanged()
            } catch (t: Throwable) {
                fail("更新 VPN 路由失败：${t.message ?: t.javaClass.simpleName}")
            }
        }
    }

    private fun clearRecovery(failed: Boolean = false) {
        monitor?.close()
        monitor = null
        sessionArgs = null
        val pending = recovery.isNotEmpty()
        recovery = ""
        if (pending) sendStateChanged(recoveryFailed = failed)
    }

    @Synchronized
    internal fun stopVpn(deleteInstance: Boolean) {
        Log.i(TAG, "stopVpn deleteInstance=$deleteInstance")
        // 和 doStart 的写入串行，避免两边交错改 running/instanceName/currentParams。
        synchronized(this) {
            clearRecovery()
            startThread?.interrupt()
            startThread = null
            stopRouteMonitor()
            runCatching { EasyTierJNI.setInstanceEventCallback(null) }
            stopVpnLocked(deleteInstance)
            clearForegroundNotification()
        }
        stopSelf()
        sendStateChanged()
    }

    private fun stopVpnLocked(deleteInstance: Boolean) {
        eventGeneration.incrementAndGet()
        running = false
        currentParams = null
        currentRoutes = emptyList()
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

    @Synchronized
    private fun fail(message: String) {
        Log.w(TAG, "fail: $message")
        if (recovery.isNotEmpty()) showRecoveryNotice()
        clearRecovery(failed = true)
        lastError = message
        stopRouteMonitor()
        runCatching { EasyTierJNI.setInstanceEventCallback(null) }
        stopVpnLocked(deleteInstance = true)
        clearForegroundNotification()
        stopSelf()
        sendStateChanged()
    }

    private fun addAddress(builder: Builder, cidr: String) {
        val value = cidr.trim()
        if (value.isEmpty() || value.equals("null", ignoreCase = true)) return
        val (ip, prefix) = parseCidr(value)
        builder.addAddress(ip, prefix)
    }

    private fun ensureKernelLoaded(kernelPath: String?) {
        val requested = kernelPath?.trim().orEmpty()
        if (requested.isEmpty()) {
            throw IllegalStateException("尚未选择 EasyTier 内核，请先在设置中下载")
        }
        if (!File(requested).isFile) {
            throw IllegalStateException("内核文件不存在：$requested")
        }
        EasyTierJNI.ensureLoaded(requested)
    }

    /** 10.144.0.1 与 10.144.0.1/24 视为同一个地址，避免无意义重建。 */
    private fun sameAddress(left: List<String>, right: List<String>): Boolean {
        if (left.size != right.size) return false
        return left.indices.all { index ->
            runCatching { parseCidr(left[index]) == parseCidr(right[index]) }
                .getOrDefault(false)
        }
    }

    private fun addRoute(builder: Builder, cidr: String) {
        val value = cidr.trim()
        if (value.isEmpty() || value.equals("null", ignoreCase = true)) return
        val (ip, prefix) = parseCidr(value)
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

    private fun openMainApp(): PendingIntent? =
        packageManager.getLaunchIntentForPackage(MAIN_APP_PACKAGE)?.let {
            PendingIntent.getActivity(
                this,
                0,
                it.apply {
                    addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                },
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
        }
    private fun showRecoveryNotice() {
        if (!hasNotificationPermission()) return
        val notice = NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_vpn)
            .setContentTitle("组网未恢复，请打开 hppet 重新连接")
            .setContentText("请检查 VPN 占用状态、授权和已选内核")
            .setAutoCancel(true)
            .setContentIntent(openMainApp())
            .build()
        getSystemService(NotificationManager::class.java)?.notify(RECOVERY_NOTICE_ID, notice)
    }

    private fun buildNotification(title: String, text: String): Notification {
        val stopIntent = Intent(this, EasyTierVpnService::class.java).apply {
            action = ACTION_STOP
        }
        val stopPending = PendingIntent.getService(
            this,
            1,
            stopIntent,
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val builder = NotificationCompat.Builder(this, CHANNEL_ID)
            .setContentTitle(title)
            .setContentText(text)
            .setSmallIcon(R.drawable.ic_vpn)
            .setOngoing(true)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .addAction(R.drawable.ic_vpn, if (recovery.isEmpty()) "断开" else "取消恢复", stopPending)
            .setContentIntent(openMainApp())
        return builder.build()
    }

    @Synchronized
    override fun onRevoke() {
        val watcher = monitor
        val args = sessionArgs
        if (!running || watcher == null || args == null) {
            if (running && watcher == null) showRecoveryNotice()
            stopVpn(deleteInstance = true)
            return
        }
        // 不调用默认的 stopSelf()。立即交还 TUN、销毁内核实例，只保留等待通知和监听器。
        Log.i(TAG, "VPN revoked, waiting for a replacement VPN")
        recovery = "waiting"
        watcher.onRevoked()
        stopRouteMonitor()
        runCatching { EasyTierJNI.setInstanceEventCallback(null) }
        stopVpnLocked(deleteInstance = true)
        showForegroundNotification(args.title, "等待其他 VPN 关闭后恢复组网")
        sendStateChanged()
    }

    @Synchronized
    private fun onRecoveryEvent(watcher: VpnRecoveryMonitor, released: Boolean) {
        if (watcher !== monitor || recovery != "waiting") return
        val args = sessionArgs
        if (!released || args == null) {
            stopVpn(deleteInstance = true)
            return
        }
        watcher.close()
        monitor = null
        recovery = "restoring"
        showForegroundNotification(args.title, "正在恢复组网…")
        sendStateChanged()
        val thread = Thread({
            try {
                synchronized(this) {
                    if (startThread !== Thread.currentThread() || recovery != "restoring") return@Thread
                    // prepare 本身就可能抢走 VPN，必须在确认空闲后才调用。后台绝不拉起授权页。
                    vpnStartBlockReason()?.let { error(it) }
                    check(VpnService.prepare(this) == null) { "需要重新确认 VPN 授权" }
                }
                doStart(args)
            } catch (e: Exception) {
                synchronized(this) {
                    if (startThread === Thread.currentThread()) fail(e.message ?: "自动恢复失败")
                }
            } finally {
                synchronized(this) {
                    if (startThread === Thread.currentThread()) startThread = null
                }
            }
        }, "hppet-vpn-resume")
        startThread = thread
        thread.start()
    }

    override fun onDestroy() {
        Log.i(TAG, "onDestroy")
        startThread?.interrupt()
        stopRouteMonitor()
        runCatching { EasyTierJNI.setInstanceEventCallback(null) }
        synchronized(this) {
            val wasActive = hasSession()
            startThread = null
            clearRecovery()
            // 服务被系统回收时也要删除内核实例，避免下次启动同名实例冲突
            stopVpnLocked(deleteInstance = true)
            instance = null
            foregroundNotificationKey = null
            if (wasActive) sendStateChanged()
        }
        super.onDestroy()
    }
}

private data class ServiceStartArgs(
    val instanceName: String,
    val config: String,
    val ipv4: String?,
    val ipv6: String?,
    val routes: List<String>,
    val dns: List<String>,
    val mtu: Int,
    val title: String,
    val text: String,
    val waitForIpMs: Long,
    val kernelPath: String?,
) {
    companion object {
        fun fromJson(json: JSONObject): ServiceStartArgs = ServiceStartArgs(
            instanceName = json.optString("instanceName"),
            config = json.optString("config"),
            ipv4 = json.optStringOrNull("ipv4"),
            ipv6 = json.optStringOrNull("ipv6"),
            routes = json.optJSONArray("routes").toList(),
            dns = json.optJSONArray("dns").toList(),
            mtu = json.optInt("mtu", 1300),
            title = json.optString("title", "hppet"),
            text = json.optString("text", "组网运行中"),
            waitForIpMs = json.optLong("waitForIpMs", 30_000),
            kernelPath = json.optStringOrNull("kernelPath"),
        )
    }
}

private fun JSONObject.optStringOrNull(key: String): String? =
    if (isNull(key)) {
        null
    } else {
        // org.json 的 optString 会把 JSON null 转成字面量 "null"，必须过滤。
        optString(key).trim().takeIf { it.isNotEmpty() && !it.equals("null", ignoreCase = true) }
    }

private fun JSONArray?.toList(): List<String> {
    if (this == null) return emptyList()
    val out = ArrayList<String>(length())
    for (i in 0 until length()) {
        val value = optString(i, "")
        if (value.isNotBlank()) out.add(value)
    }
    return out
}
