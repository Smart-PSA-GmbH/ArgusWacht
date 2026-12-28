// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.URL
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager

internal class Revoked : IOException()
internal class PairDenied : IOException()

internal class Endpoint(val url: String, val pin: String) {
    init {
        val ip = Regex("https://([0-9.]{7,15}):9643").matchEntire(url)?.groupValues?.get(1)
        require(ip != null && pin.matches(Regex("[a-f0-9]{64}")))
        val parts = ip.split('.').map { text ->
            val part = text.toIntOrNull()
            require(part != null && part in 0..255 && text == part.toString())
            part
        }
        require(parts.size == 4 && (parts[0] == 10 ||
            (parts[0] == 172 && parts[1] in 16..31) ||
            (parts[0] == 192 && parts[1] == 168)))
    }
}

internal val linkedDeviceId = Regex("[A-Z2-7]{26}")
private val legacyDeviceId = Regex("[A-Za-z0-9_-]{22}")

internal class Login(val endpoint: Endpoint, val token: String, val deviceId: String?) {
    init {
        require(secretFormat.matches(token))
        require(deviceId == null || linkedDeviceId.matches(deviceId) || legacyDeviceId.matches(deviceId))
    }
}

private val secretFormat = Regex("[A-Za-z0-9_-]{43}")
private val idFormat = Regex("[0-9a-f]{24}")
private val timestampFormat = Regex("""[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z""")
internal typealias Alarm = Map<String, String>

// The QR binds this receiver to the exact certificate, including when a
// different certificate would otherwise be trusted by the system.
internal class PinnedTrust(pin: String) : X509TrustManager {
    private val digest = pin.chunked(2).map { it.toInt(16).toByte() }.toByteArray()

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        val leaf = chain?.firstOrNull() ?: throw CertificateException()
        val actual = MessageDigest.getInstance("SHA-256").digest(leaf.encoded)
        if (!MessageDigest.isEqual(actual, digest)) throw CertificateException()
        leaf.checkValidity()
    }

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        throw CertificateException()
    }

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

internal class LanApi(
    private val endpoint: Endpoint,
    private val open: (URL) -> HttpsURLConnection,
) {
    private val sockets = SSLContext.getInstance("TLS").apply {
        init(null, arrayOf(PinnedTrust(endpoint.pin)), null)
    }.socketFactory

    fun pair(code: String, expectedId: String?): Login {
        require(secretFormat.matches(code))
        require(expectedId == null || linkedDeviceId.matches(expectedId))
        val response = request("/v1/pair", null, JSONObject().put("code", code))
        val deviceId = response.opt("id") as? String ?: throw PairDenied()
        if (expectedId != null) {
            if (deviceId != expectedId) throw PairDenied()
        } else if (!legacyDeviceId.matches(deviceId)) {
            throw PairDenied()
        }
        val token = response.opt("token") as? String ?: throw PairDenied()
        return Login(endpoint, token, deviceId)
    }

    fun alarms(login: Login, wait: Boolean): List<Alarm> {
        val response = request("/v1/alarms?wait=" + if (wait) "25" else "0", login)
        val rows = response.getJSONArray("alarms")
        require(rows.length() <= 20)
        return List(rows.length()) { i ->
            val row = rows.getJSONObject(i)
            val fields = listOf("id", "title", "host", "service", "time", "status").associateWith { key ->
                (row.get(key) as String).also { require(it.length <= 256) }
            }
            require(idFormat.matches(fields.getValue("id")))
            require(timestampFormat.matches(fields.getValue("time")))
            AlarmNotice.network(fields.getValue("status"))
            fields
        }
    }

    fun received(login: Login, id: String) {
        require(idFormat.matches(id))
        request("/v1/received", login, JSONObject().put("id", id), 204)
    }

    private fun request(
        path: String, login: Login?, body: JSONObject? = null, expected: Int = 200,
    ): JSONObject {
        val connection = open(URL(endpoint.url + path))
        try {
            connection.sslSocketFactory = sockets
            connection.instanceFollowRedirects = false
            connection.useCaches = false
            connection.connectTimeout = 5_000
            connection.readTimeout = if (body == null) 35_000 else 8_000
            connection.setRequestProperty("Accept", "application/json")
            if (login != null) connection.setRequestProperty("Authorization", "Bearer " + login.token)
            if (body != null) {
                val bytes = body.toString().toByteArray()
                connection.requestMethod = "POST"
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                connection.setFixedLengthStreamingMode(bytes.size)
                connection.outputStream.use { it.write(bytes) }
            }
            val code = connection.responseCode
            if (login != null && code == 401) throw Revoked()
            if (code != expected) {
                if (login == null && code in 400..499) throw PairDenied()
                throw IOException()
            }
            if (code == 204) return JSONObject()
            val data = ByteArrayOutputStream()
            connection.inputStream.use { stream ->
                val buffer = ByteArray(4096)
                while (true) {
                    val count = stream.read(buffer)
                    if (count < 0) break
                    if (data.size() + count > 64 * 1024) throw IOException()
                    data.write(buffer, 0, count)
                }
            }
            return JSONObject(data.toString("UTF-8"))
        } finally {
            connection.disconnect()
        }
    }
}
