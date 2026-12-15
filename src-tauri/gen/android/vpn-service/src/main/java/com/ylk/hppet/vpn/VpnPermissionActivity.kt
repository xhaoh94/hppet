package com.ylk.hppet.vpn

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.util.Log

/** 主包显式打开的透明授权页。只有新协议的同签名主包才能取得控制 Binder。 */
class VpnPermissionActivity : Activity() {
    private val foregroundConnect get() = intent.action == ACTION_CONNECT
    private var binding: ForegroundBinding? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (foregroundConnect && (callingPackage != MAIN_PACKAGE ||
                packageManager.checkSignatures(packageName, MAIN_PACKAGE) != PackageManager.SIGNATURE_MATCH)) {
            fail("无法验证 VPN 请求来源")
            return
        }
        if (savedInstanceState != null && savedInstanceState.getBoolean("awaitingBinding").not()) return
        try {
            vpnStartBlockReason()?.let {
                fail(it)
                return
            }
            val prepareIntent = VpnService.prepare(this)
            if (prepareIntent != null) {
                startActivityForResult(prepareIntent, REQ_VPN_PERMISSION)
            } else {
                onAuthorized()
            }
        } catch (e: Exception) {
            fail("无法打开系统 VPN 授权：${e.message}")
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != REQ_VPN_PERMISSION) return
        if (resultCode == RESULT_OK) onAuthorized() else fail("已取消 VPN 授权")
    }

    private fun onAuthorized() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFICATIONS)
            return
        }
        connect()
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        // Android 允许不显示通知的 VPN；拒绝通知不等于拒绝 VPN。
        if (requestCode == REQ_NOTIFICATIONS) connect()
    }

    private fun connect() {
        if (!foregroundConnect) {
            // 兼容已将启动参数交给桥接服务的 0.1.11 / 0.1.12 主包。
            startService(Intent(this, VpnBridgeService::class.java)
                .setAction(VpnBridgeService.ACTION_START_PENDING))
            finish()
            return
        }
        val owner = intent.extras?.getBinder("client")
        if (owner == null) {
            // 主包已接管运行中的服务，只需确认授权。
            setResult(RESULT_OK)
            finish()
            return
        }
        val pending = ForegroundBinding(applicationContext, owner) { binder, error ->
            binding = null
            if (isFinishing || isDestroyed) return@ForegroundBinding
            if (binder == null) {
                fail(error ?: "VPN 服务绑定失败")
            } else {
                setResult(RESULT_OK, Intent().putExtras(Bundle().apply { putBinder("bridge", binder) }))
                finish()
            }
        }
        binding = pending
        pending.connect()
    }

    private fun fail(message: String) {
        Log.w(TAG, message)
        if (!foregroundConnect) VpnBridgeService.clearPending()
        setResult(RESULT_CANCELED, Intent().putExtra("error", message))
        finish()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        outState.putBoolean("awaitingBinding", binding != null)
        super.onSaveInstanceState(outState)
    }

    override fun onDestroy() {
        binding?.close("VPN 授权页已关闭")
        super.onDestroy()
    }

    companion object {
        private const val TAG = "hppet-vpn"
        private const val MAIN_PACKAGE = "com.ylk.hppet"
        private const val ACTION_CONNECT = "com.ylk.hppet.vpn.action.CONNECT"
        private const val REQ_VPN_PERMISSION = 1001
        private const val REQ_NOTIFICATIONS = 1002
    }
}
