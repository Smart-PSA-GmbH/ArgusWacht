// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Handler
import android.os.Looper
import kotlin.concurrent.thread

class AlarmReceiverService : Service() {
    companion object {
        const val STOP = "com.smartpsa.arguswacht.PAUSE"
        @Volatile private var enabled = false
        @Volatile private var running = false
        @Volatile private var connected = false
        @Volatile private var lastContact = 0L

        fun start(context: Context) {
            val intent = Intent(context, AlarmReceiverService::class.java)
            enabled = true
            try {
                if (Build.VERSION.SDK_INT >= 26) context.startForegroundService(intent)
                else context.startService(intent)
            } catch (e: Exception) {
                enabled = false
                throw e
            }
        }

        fun stop(context: Context) {
            enabled = false
            context.stopService(Intent(context, AlarmReceiverService::class.java))
        }

        fun status(context: Context, readOnly: Boolean = false): Map<String, Any> {
            val login = ReceiverVault.login(context)
            val active = login != null && enabled && running
            val normalAllowed = Alerts.allowed(context, critical = false)
            val criticalAllowed = Alerts.allowed(context, critical = true)
            val allowed = normalAllowed || criticalAllowed
            val result = mutableMapOf<String, Any>(
                "paired" to (login != null),
                "enabled" to (login != null && enabled),
                "connected" to (active && connected && System.currentTimeMillis() - lastContact in 0..45_000L),
                "notifications" to allowed,
                "normalNotifications" to normalAllowed,
                "criticalNotifications" to criticalAllowed,
                "background" to (active && allowed),
                "critical" to Alerts.audible(context),
                "url" to (login?.endpoint?.url ?: ""),
                "ssid" to "",
                "lastContact" to (if (login == null) 0L else lastContact),
                "alarms" to ReceiverVault.history(context, readOnly),
            )
            login?.deviceId?.let { result["deviceId"] = it }
            return result
        }

        // Hold the same monitor as save/forget through both the ID check and service stop.
        fun forgetLinked(context: Context, deviceId: String?): Boolean = synchronized(ReceiverVault) {
            if (deviceId == null || !linkedDeviceId.matches(deviceId) ||
                ReceiverVault.login(context)?.deviceId != deviceId) return@synchronized false
            stop(context)
            forget(context)
            true
        }

        fun forget(context: Context) {
            ReceiverVault.forget(context)
            lastContact = 0
        }
    }

    private val main = Handler(Looper.getMainLooper())
    private var worker: Thread? = null
    @Volatile private var stopped = false
    @Volatile private var route: WifiRoute? = null

    override fun onBind(intent: Intent?) = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        Alerts.createChannels(this)
        if (intent?.action == STOP || (intent != null && !enabled) || !Alerts.canReceive(this)) {
            enabled = false
            stopSelf()
            return START_NOT_STICKY
        }
        // A null intent is Android restarting the existing user-armed service.
        enabled = true
        startForeground(Alerts.SERVICE_ID, Alerts.foreground(this, connected))
        if (worker == null) {
            running = true
            worker = thread(name = "lan-receiver") {
                try {
                    receive()
                } catch (_: Exception) {
                    // A broken key, local permissions or service shutdown must
                    // not leak credentials or URLs to system logs.
                } finally {
                    main.post { if (!stopped) stopSelf() }
                }
            }
        }
        return START_STICKY
    }

    private fun connection(online: Boolean) {
        main.post {
            if (stopped || !enabled) return@post
            if (online) lastContact = System.currentTimeMillis()
            if (connected != online) {
                connected = online
                Alerts.update(this, online)
            }
        }
    }

    private fun receive() {
        val login = ReceiverVault.login(this) ?: return
        WifiRoute(this) { connection(false) }.use { wifi ->
            route = wifi
            val api = LanApi(login.endpoint, wifi::open)
            var backoff = 1000L
            var wait = false
            while (!stopped && enabled && Alerts.canReceive(this)) {
                try {
                    ReceiverVault.history(this)
                    val batch = api.alarms(login, wait)
                    connection(true)
                    // Deliver each channel independently. A blocked notification
                    // must not receive a receipt or block the other channel.
                    val delivered = batch.filter { alarm ->
                        if (stopped || !enabled) return
                        ReceiverVault.deliver(this, login, alarm)
                    }
                    for (alarm in delivered) {
                        if (stopped || !enabled) return
                        api.received(login, alarm.getValue("id"))
                    }
                    wait = true
                    backoff = 1000L
                    Thread.sleep(if (delivered.size == batch.size) 250L else 3_000L)
                } catch (_: Revoked) {
                    ReceiverVault.forget(this, login)
                    return
                } catch (_: InterruptedException) {
                    return
                } catch (_: Exception) {
                    connection(false)
                    wait = false
                    Thread.sleep(backoff)
                    backoff = minOf(backoff * 2, 15_000L)
                }
            }
        }
    }

    override fun onDestroy() {
        stopped = true
        enabled = false
        running = false
        connected = false
        worker?.interrupt()
        route?.let { link -> thread(name = "lan-cancel") { link.cancel() } }
        super.onDestroy()
    }
}
