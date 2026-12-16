package com.ylk.hppet.vpn

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.util.Log

/** 主 App 被卸载后，提示用户一并卸载没有桌面图标的 VPN 服务组件。 */
object UninstallNotifications {
    private const val NOTIFICATION_ID = 99

    fun show(context: Context) {
        runCatching {
            EasyTierVpnService.ensureChannel(context)
            val deleteIntent = Intent(
                Intent.ACTION_DELETE,
                Uri.fromParts("package", context.packageName, null),
            )
            val pending = PendingIntent.getActivity(
                context,
                3,
                deleteIntent,
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            val notification = Notification.Builder(context, EasyTierVpnService.CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_vpn)
                .setContentTitle("hppet 已卸载")
                .setContentText("点此卸载 VPN 服务组件")
                .setContentIntent(pending)
                .setOnlyAlertOnce(true)
                .setAutoCancel(true)
                .build()
            context.getSystemService(NotificationManager::class.java)
                .notify(NOTIFICATION_ID, notification)
        }.onFailure { Log.w("hppet-vpn", "无法发送服务组件卸载提示", it) }
    }
}
