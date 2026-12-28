// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import org.json.JSONObject
import java.io.File
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

internal const val RETENTION_MS = 15 * 60_000L

// One app-private encrypted snapshot. The system key is never exported.
// Only opaque notification IDs survive process death for safe retries.
internal object ReceiverVault {
    private const val KEY = "arguswacht.lan.v1"
    private const val GCM = "AES/GCM/NoPadding"
    private var current: Login? = null
    private var posted = mapOf<String, Long>()
    private val recent = mutableListOf<Pair<Long, Alarm>>()

    private fun storage(context: Context) = AtomicFile(File(context.noBackupFilesDir, "receiver.v1"))
    private fun store() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    private fun key(): SecretKey {
        val existing = store().getKey(KEY, null)
        if (existing != null) return existing as SecretKey
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        val params = KeyGenParameterSpec.Builder(KEY, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        generator.init(params)
        return generator.generateKey()
    }

    private fun write(context: Context, login: Login, ids: Map<String, Long>) {
        val bytes = JSONObject()
            .put("url", login.endpoint.url)
            .put("pin", login.endpoint.pin)
            .put("token", login.token)
            .put("deviceId", login.deviceId)
            .put("posted", JSONObject(ids))
            .toString().toByteArray()
        val cipher = Cipher.getInstance(GCM)
        cipher.init(Cipher.ENCRYPT_MODE, key())
        val file = storage(context)
        val output = file.startWrite()
        try {
            check(cipher.iv.size == 12)
            output.write(cipher.iv)
            output.write(cipher.doFinal(bytes))
            file.finishWrite(output)
        } catch (e: Exception) {
            file.failWrite(output)
            throw e
        } finally {
            bytes.fill(0)
        }
    }

    @Synchronized
    fun login(context: Context): Login? {
        current?.let { return it }
        val file = storage(context)
        if (!file.baseFile.exists()) return null
        val encrypted = file.readFully()
        val cipher = Cipher.getInstance(GCM)
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, encrypted, 0, 12))
        val bytes = cipher.doFinal(encrypted, 12, encrypted.size - 12)
        val snapshot = JSONObject(String(bytes, Charsets.UTF_8))
        bytes.fill(0)
        val history = snapshot.getJSONObject("posted")
        posted = history.keys().asSequence().associateWith { history.getLong(it) }
        val endpoint = Endpoint(snapshot.getString("url"), snapshot.getString("pin"))
        // Old snapshots did not record an ID. Keep them independent of any personal login.
        val deviceId = if (snapshot.has("deviceId")) snapshot.getString("deviceId") else null
        return Login(endpoint, snapshot.getString("token"), deviceId).also { current = it }
    }

    @Synchronized
    fun save(context: Context, login: Login) {
        check(this.login(context) == null)
        write(context, login, emptyMap())
        current = login
    }

    @Synchronized
    fun forget(context: Context, expected: Login? = null) {
        if (expected != null && current !== expected) return
        current = null
        posted = emptyMap()
        recent.clear()
        storage(context).delete()
        store().deleteEntry(KEY)
        Alerts.dismiss(context)
    }

    @Synchronized
    fun history(context: Context, readOnly: Boolean = false): List<Alarm> {
        val now = System.currentTimeMillis()
        if (readOnly) return recent.filter { now - it.first in 0 until RETENTION_MS }.map { it.second }
        recent.removeAll { now - it.first !in 0 until RETENTION_MS }
        val active = posted.filterValues { now - it in 0 until RETENTION_MS }
        val login = current
        if (login != null && posted.size != active.size) {
            write(context, login, active)
            posted = active
        }
        return recent.map { it.second }
    }

    // A failed receipt POST can replay a batch. Commit after scheduling
    // locally and before telling the server that the device received it.
    @Synchronized
    fun deliver(context: Context, login: Login, alarm: Alarm): Boolean {
        check(current === login)
        val id = alarm.getValue("id")
        if (posted.containsKey(id)) return true
        if (!Alerts.post(context, alarm)) return false
        val now = System.currentTimeMillis()
        val updated = posted + (id to now)
        write(context, login, updated)
        posted = updated
        recent.add(0, now to alarm)
        if (recent.size > 20) recent.removeAt(recent.lastIndex)
        return true
    }
}
