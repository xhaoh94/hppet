package com.ylk.hppet.vpn

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.util.Log

/**
 * 服务包的透明授权页，由主 App 显式启动。
 * 授权完成后启动 VpnBridgeService 里保存的待启动参数。
 */
class VpnPermissionActivity : Activity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        Log.i(TAG, "permission activity created")

        val prepareIntent = VpnService.prepare(this)
        if (prepareIntent != null) {
            Log.i(TAG, "requesting vpn permission")
            startActivityForResult(prepareIntent, REQ_VPN_PERMISSION)
        } else {
            Log.i(TAG, "vpn already prepared")
            startPendingAndFinish()
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQ_VPN_PERMISSION) {
            if (resultCode == RESULT_OK) {
                Log.i(TAG, "vpn permission granted")
                startPendingAndFinish()
            } else {
                Log.w(TAG, "vpn permission denied")
                VpnBridgeService.clearPending()
                finish()
            }
        }
    }

    private fun startPendingAndFinish() {
        requestNotificationPermission()
        val intent = Intent(this, VpnBridgeService::class.java)
            .setAction(VpnBridgeService.ACTION_START_PENDING)
        startService(intent)
        finish()
    }

    private fun requestNotificationPermission() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) ==
            PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        runCatching {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFICATIONS)
        }
    }

    companion object {
        private const val TAG = "hppet-vpn"
        private const val REQ_VPN_PERMISSION = 1001
        private const val REQ_NOTIFICATIONS = 1002
    }
}