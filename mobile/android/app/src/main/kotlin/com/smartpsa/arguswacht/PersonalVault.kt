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

// Separate key and snapshot for the personal login. Alarm credentials stay in ReceiverVault.
internal object PersonalVault {
    private const val KEY = "arguswacht.personal.v1"
    private const val GCM = "AES/GCM/NoPadding"

    @Synchronized
    fun access(context: Context, method: String, data: Any?): String? {
        val file = AtomicFile(File(context.noBackupFilesDir, "personal.v1"))
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        when (method) {
            "clear" -> {
                file.delete()
                store.deleteEntry(KEY)
            }
            "read" -> return read(file, store)
            "link" -> {
                val args = data as? Map<*, *> ?: throw IllegalArgumentException()
                val token = args["token"] as? String ?: throw IllegalArgumentException()
                val deviceId = args["deviceId"] as? String ?: throw IllegalArgumentException()
                require(token.isNotEmpty() && linkedDeviceId.matches(deviceId))
                val snapshot = JSONObject(checkNotNull(read(file, store)))
                check(snapshot.opt("token") == token)
                if (snapshot.has("device_id")) {
                    check(snapshot.opt("device_id") == deviceId)
                    return null
                }
                val updated = snapshot.put("device_id", deviceId).toString()
                write(file, store.getKey(KEY, null) as SecretKey, updated)
            }
            "write" -> {
                require(data is String && data.toByteArray().size in 1..8192)
                check(!file.baseFile.exists())
                val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
                generator.init(KeyGenParameterSpec.Builder(KEY,
                    KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setKeySize(256).build())
                write(file, generator.generateKey(), data)
            }
            else -> throw IllegalArgumentException()
        }
        return null
    }

    private fun read(file: AtomicFile, store: KeyStore): String? {
        if (!file.baseFile.exists()) return null
        val encrypted = file.readFully()
        require(encrypted.size in 29..8220)
        val cipher = Cipher.getInstance(GCM)
        cipher.init(Cipher.DECRYPT_MODE, store.getKey(KEY, null) as SecretKey,
            GCMParameterSpec(128, encrypted, 0, 12))
        val plain = cipher.doFinal(encrypted, 12, encrypted.size - 12)
        return try {
            String(plain, Charsets.UTF_8)
        } finally {
            plain.fill(0)
        }
    }

    private fun write(file: AtomicFile, key: SecretKey, data: String) {
        val cipher = Cipher.getInstance(GCM)
        cipher.init(Cipher.ENCRYPT_MODE, key)
        check(cipher.iv.size == 12)
        val plain = data.toByteArray()
        try {
            require(plain.size in 1..8192)
            val output = file.startWrite()
            try {
                output.write(cipher.iv)
                output.write(cipher.doFinal(plain))
                file.finishWrite(output)
            } catch (e: Exception) {
                file.failWrite(output)
                throw e
            }
        } finally {
            plain.fill(0)
        }
    }
}
