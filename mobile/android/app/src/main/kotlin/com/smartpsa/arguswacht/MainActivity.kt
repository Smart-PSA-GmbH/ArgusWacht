// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors
import javax.net.ssl.SSLException

class MainActivity : FlutterActivity() {
    private val worker = Executors.newSingleThreadExecutor()
    private var permissionAction: (() -> Unit)? = null
    private var scanResult: MethodChannel.Result? = null
    private var channel: MethodChannel? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        Alerts.createChannels(this)
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "com.smartpsa.arguswacht/lan")
        channel?.setMethodCallHandler(::handle)
    }

    @Suppress("DEPRECATION")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode != 7414) {
            super.onActivityResult(requestCode, resultCode, data)
            return
        }
        val callback = scanResult ?: return
        scanResult = null
        when (resultCode) {
            RESULT_OK -> callback.success(data?.getStringExtra(ScanActivity.VALUE))
            ScanActivity.DENIED -> callback.error("camera", "Bitte den Kamerazugriff für ArgusWacht in Android erlauben.", null)
            ScanActivity.FAILED -> callback.error("camera", "Die Kamera konnte nicht geöffnet werden.", null)
            else -> callback.success(null)
        }
    }

    @Suppress("DEPRECATION")
    private fun handle(call: MethodCall, result: MethodChannel.Result) {
        if (call.method == "scan") {
            if (scanResult != null) {
                result.error("busy", "Der QR-Scanner ist bereits geöffnet.", null)
                return
            }
            scanResult = result
            try {
                startActivityForResult(Intent(this, ScanActivity::class.java), 7414)
            } catch (_: Exception) {
                scanResult = null
                result.error("camera", "Der QR-Scanner konnte nicht geöffnet werden.", null)
            }
            return
        }
        if (call.method !in setOf("status", "pair", "start", "stop", "forget", "test")) {
            result.notImplemented()
            return
        }
        val starting = call.method == "start" || call.method == "pair"
        if (call.method == "test" && (call.arguments as? Map<*, *>)?.get("critical") !is Boolean) {
            result.error("invalid", "Bitte die Art der Testmeldung auswählen.", null)
            return
        }
        if ((starting || call.method == "test") && Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            if (permissionAction != null) {
                result.error("busy", "Die Berechtigungsabfrage läuft bereits.", null)
                return
            }
            permissionAction = { run(call, result, starting) }
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 7413)
            return
        }
        run(call, result, starting)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, results: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, results)
        if (requestCode == 7413) {
            val action = permissionAction
            permissionAction = null
            action?.invoke()
        }
    }

    private fun run(call: MethodCall, result: MethodChannel.Result, starting: Boolean) {
        val testing = call.method == "test"
        val critical = !testing || call.argument<Boolean>("critical") == true
        if ((starting || testing) && !Alerts.allowed(this, critical)) {
            val channel = if (critical) "Kritische IT-Alarme" else "Normale Testmeldungen"
            result.error("notifications", "Bitte Benachrichtigungen und den Kanal „$channel“ in Android erlauben.", null)
            return
        }
        val context = applicationContext
        if (call.method == "stop" || call.method == "forget") AlarmReceiverService.stop(context)
        worker.execute {
            try {
                when (call.method) {
                    "pair" -> {
                        if (ReceiverVault.login(context) != null) {
                            failure(result, "paired", "Bitte zuerst die bisherige Verbindung entfernen.")
                            return@execute
                        }
                        val endpoint = Endpoint(call.argument<String>("url").orEmpty(), call.argument<String>("pin").orEmpty())
                        val code = call.argument<String>("code").orEmpty()
                        val login = WifiRoute(context).use { wifi -> LanApi(endpoint, wifi::open).pair(code) }
                        ReceiverVault.save(context, login)
                    }
                    "start" -> if (ReceiverVault.login(context) == null) {
                        failure(result, "unpaired", "Bitte zuerst einen QR-Code der Zentrale scannen.")
                        return@execute
                    }
                    "forget" -> AlarmReceiverService.forget(context)
                }
                if (starting && !isDestroyed) AlarmReceiverService.start(context)
                val status = AlarmReceiverService.status(context)
                if (testing) Alerts.scheduleTest(context, critical)
                runOnUiThread { result.success(status) }
            } catch (_: PairDenied) {
                failure(result, "pairing", "Die Zentrale hat die Kopplung abgelehnt. Bitte einen neuen QR-Code erstellen.")
            } catch (_: SSLException) {
                failure(result, "tls", "Das Zertifikat der Zentrale konnte nicht bestätigt werden. Bitte QR-Code prüfen.")
            } catch (_: IllegalArgumentException) {
                failure(result, "invalid", "Ungültiger QR-Code für die lokale Zentrale.")
            } catch (_: java.io.IOException) {
                failure(result, "connection", "Verbindung fehlgeschlagen. Bitte WLAN und Zentrale prüfen.")
            } catch (_: Exception) {
                failure(result, "receiver", "WLAN-Empfang nicht verfügbar. Bitte App und Geräteberechtigungen prüfen.")
            }
        }
    }

    private fun failure(result: MethodChannel.Result, code: String, message: String) {
        runOnUiThread { result.error(code, message, null) }
    }

    override fun cleanUpFlutterEngine(flutterEngine: FlutterEngine) {
        channel?.setMethodCallHandler(null)
        channel = null
        scanResult = null
        permissionAction = null
        worker.shutdownNow()
        super.cleanUpFlutterEngine(flutterEngine)
    }
}
