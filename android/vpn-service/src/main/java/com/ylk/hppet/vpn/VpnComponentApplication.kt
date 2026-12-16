package com.ylk.hppet.vpn

import android.app.Activity
import android.app.Application
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.os.Bundle
import android.util.Log
import androidx.core.content.ContextCompat

/** 只在服务包进程仍存活时接收主包的接管请求，不靠清单广播拉起进程。 */
class VpnComponentApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        ContextCompat.registerReceiver(
            this, reconnect, IntentFilter("com.ylk.hppet.vpn.action.REATTACH"),
            "com.ylk.hppet.permission.CONNECT_VPN", null, ContextCompat.RECEIVER_EXPORTED,
        )
    }

    private val reconnect = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (!isOrderedBroadcast || packageManager.checkSignatures(
                    packageName, "com.ylk.hppet") != PackageManager.SIGNATURE_MATCH) return
            // 不带主进程令牌的是切换内核前的唤醒请求，仅确认进程已解冻。
            resultCode = Activity.RESULT_OK
            val client = intent.extras?.getBinder("client") ?: return
            val response = goAsync()
            ForegroundBinding(applicationContext, client) { binder, error ->
                if (binder != null) {
                    response.setResultExtras(Bundle().apply { putBinder("bridge", binder) })
                } else {
                    Log.w("hppet-vpn", "reattach failed: $error")
                }
                response.finish()
            }.connect()
        }
    }
}
