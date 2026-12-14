package com.ylk.hppet.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log

/** 主 App 被卸载时停止 VPN，避免留下一个还在跑的服务。 */
class MainAppRemovedReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_PACKAGE_REMOVED) return
        if (intent.getBooleanExtra(Intent.EXTRA_REPLACING, false)) return
        if (intent.data?.schemeSpecificPart != MAIN_APP_PACKAGE) return
        Log.i(TAG, "main app removed, stopping vpn")
        EasyTierVpnService.instance?.stopVpn(deleteInstance = true)
        context.stopService(Intent(context, VpnBridgeService::class.java))
        UninstallNotifications.show(context)
    }

    companion object {
        private const val TAG = "hppet-vpn"
        private const val MAIN_APP_PACKAGE = "com.ylk.hppet"
    }
}