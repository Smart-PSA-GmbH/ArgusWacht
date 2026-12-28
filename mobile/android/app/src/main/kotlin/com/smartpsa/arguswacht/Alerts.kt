// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

@file:Suppress("DEPRECATION")

package com.smartpsa.arguswacht

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.RingtoneManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import java.util.UUID

internal object Alerts {
    private const val SERVICE = "lan_status"
    private const val CRITICAL = "lan_alarms"
    private const val NORMAL = "lan_normal"
    const val SERVICE_ID = 101
    private const val ALARM_ID = 102
    private val sound = RingtoneManager.getDefaultUri(RingtoneManager.TYPE_ALARM)
    private val vibration = longArrayOf(0, 500, 300, 500, 300, 800)

    private fun manager(context: Context) = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

    fun createChannels(context: Context) {
        if (Build.VERSION.SDK_INT < 26) return
        val status = NotificationChannel(SERVICE, "WLAN-Empfang", NotificationManager.IMPORTANCE_LOW)
        val normal = NotificationChannel(NORMAL, "Normale IT-Hinweise", NotificationManager.IMPORTANCE_DEFAULT)
        normal.description = "Hinweise der Zentrale und normale Testmeldungen"
        normal.lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        val alarms = NotificationChannel(CRITICAL, "Kritische IT-Alarme", NotificationManager.IMPORTANCE_HIGH)
        alarms.lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        alarms.description = "Kritische IT-Alarme und kritische Testmeldungen"
        alarms.enableVibration(true)
        alarms.vibrationPattern = vibration
        alarms.setSound(sound, AudioAttributes.Builder()
            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
            .setUsage(AudioAttributes.USAGE_ALARM).build())
        manager(context).createNotificationChannels(listOf(status, normal, alarms))
    }

    private fun channel(critical: Boolean) = if (critical) CRITICAL else NORMAL

    fun canReceive(context: Context): Boolean =
        allowed(context, critical = true) || allowed(context, critical = false)

    fun allowed(context: Context, critical: Boolean): Boolean {
        if (Build.VERSION.SDK_INT >= 33 &&
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return false
        val nm = manager(context)
        return nm.areNotificationsEnabled() && (Build.VERSION.SDK_INT < 26 ||
            (nm.getNotificationChannel(channel(critical))?.importance ?: 0) > NotificationManager.IMPORTANCE_NONE)
    }

    fun audible(context: Context): Boolean {
        if (!allowed(context, critical = true)) return false
        val audio = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
        if (audio.getStreamVolume(AudioManager.STREAM_ALARM) == 0) return false
        if (Build.VERSION.SDK_INT < 26) return true
        val channel = manager(context).getNotificationChannel(CRITICAL) ?: return false
        return channel.importance >= NotificationManager.IMPORTANCE_HIGH && channel.sound != null
    }

    private fun builder(context: Context, channel: String): Notification.Builder {
        val intent = Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val open = PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE)
        val builder = if (Build.VERSION.SDK_INT >= 26) Notification.Builder(context, channel)
            else Notification.Builder(context)
        return builder.setSmallIcon(R.drawable.ic_alert)
            .setContentIntent(open)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setOnlyAlertOnce(true)
    }

    fun foreground(context: Context, connected: Boolean): Notification {
        val intent = Intent(context, AlarmReceiverService::class.java).setAction(AlarmReceiverService.STOP)
        val pause = PendingIntent.getService(context, 1, intent, PendingIntent.FLAG_IMMUTABLE)
        val status = if (connected) "Mit der Zentrale verbunden" else "Warte auf die Zentrale im WLAN"
        return builder(context, SERVICE)
            .setContentTitle("ArgusWacht · WLAN-Empfang")
            .setContentText(status)
            .setOngoing(true)
            .setPriority(Notification.PRIORITY_LOW)
            .addAction(Notification.Action.Builder(null, "Pausieren", pause).build())
            .build()
    }

    fun update(context: Context, connected: Boolean) {
        if (canReceive(context)) manager(context).notify(SERVICE_ID, foreground(context, connected))
    }

    fun post(context: Context, alarm: Alarm): Boolean =
        post(context, alarm.getValue("id"), AlarmNotice.network(alarm.getValue("status")))

    private fun post(context: Context, tag: String, notice: AlarmNotice): Boolean {
        if (!allowed(context, notice.critical)) return false
        val notification = builder(context, channel(notice.critical))
            .setContentTitle(notice.title)
            .setContentText(notice.body)
            .setAutoCancel(true)
            .setCategory(if (notice.critical) Notification.CATEGORY_ALARM else Notification.CATEGORY_STATUS)
        if (Build.VERSION.SDK_INT >= 26) {
            notification.setTimeoutAfter(RETENTION_MS)
        } else if (notice.critical) {
            notification.setPriority(Notification.PRIORITY_HIGH)
                .setSound(sound, AudioManager.STREAM_ALARM)
                .setVibrate(vibration)
        } else {
            notification.setDefaults(Notification.DEFAULT_SOUND)
        }
        manager(context).notify(tag, ALARM_ID, notification.build())
        return true
    }

    // Only the explicit device test needs a delay to let the user lock the
    // phone. Keep its CPU awake briefly without turning the screen back on.
    fun scheduleTest(context: Context, critical: Boolean) {
        val app = context.applicationContext
        val notice = AlarmNotice.deviceTest(critical)
        val power = app.getSystemService(Context.POWER_SERVICE) as PowerManager
        val wake = power.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "ArgusWacht:DeviceTest")
        wake.setReferenceCounted(false)
        wake.acquire(notice.delayMs + 3_000L)
        val scheduled = Handler(Looper.getMainLooper()).postDelayed({
            try {
                post(app, UUID.randomUUID().toString(), notice)
            } catch (_: SecurityException) {
                // Permission may have been withdrawn during the countdown.
            } finally {
                if (wake.isHeld) wake.release()
            }
        }, notice.delayMs)
        if (!scheduled) {
            wake.release()
            error("Test konnte nicht geplant werden")
        }
    }

    fun dismiss(context: Context) {
        val nm = manager(context)
        nm.activeNotifications.filter { it.id == ALARM_ID }.forEach { nm.cancel(it.tag, it.id) }
    }
}
