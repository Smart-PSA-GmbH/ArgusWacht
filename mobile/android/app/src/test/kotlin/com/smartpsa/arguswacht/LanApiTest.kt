// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.URL
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.Certificate
import java.security.cert.CertificateException
import java.util.Date
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager

class LanApiTest {
    private val url = "https://192.168.10.20:9643"
    private val pin = "f1".repeat(32)
    private val token = "A".repeat(43)
    private val id = "13".repeat(12)
    private val endpoint = Endpoint(url, pin)
    private val login = Login(endpoint, token, null)

    private class Response(url: URL, val status: Int, val json: String) : HttpsURLConnection(url) {
        val sent = ByteArrayOutputStream()
        var closed = false
        override fun connect() {}
        override fun disconnect() { closed = true }
        override fun usingProxy() = false
        override fun getResponseCode() = status
        override fun getInputStream() = json.byteInputStream()
        override fun getOutputStream() = sent
        override fun getCipherSuite() = "fixture"
        override fun getLocalCertificates(): Array<Certificate>? = null
        override fun getServerCertificates(): Array<Certificate> = emptyArray()
    }

    @Test
    fun onlyCanonicalPrivateIPv4AddressesAreAccepted() {
        for (ip in listOf("10.1.2.3", "172.16.0.1", "172.31.0.1", "192.168.1.1")) {
            Endpoint("https://$ip:9643", pin)
        }
        for (bad in listOf(
            "http://192.168.10.20:9643", "https://192.168.01.2:9643", "https://10.100.300.2:9643",
            "https://10.0.0.1:443", "https://localhost:9643", "https://127.0.0.1:9643",
            "https://172.15.0.1:9643", "https://172.32.0.1:9643", "https://169.254.0.1:9643",
            "https://192.168.1.2@10.0.0.1:9643", "https://[::1]:9643", "$url/", "$url?a", "$url#x",
        )) assertThrows(IllegalArgumentException::class.java) { Endpoint(bad, pin) }
        assertThrows(IllegalArgumentException::class.java) { Endpoint(url, pin.uppercase()) }
        assertThrows(IllegalArgumentException::class.java) { Endpoint(url, pin.drop(1)) }
    }

    @Test
    fun pinnedTrustRejectsAnotherOtherwiseTrustedCertificate() {
        val factory = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm())
        factory.init(null as KeyStore?)
        val roots = factory.trustManagers.filterIsInstance<X509TrustManager>().first()
            .acceptedIssuers.filter { it.notBefore.before(Date()) && it.notAfter.after(Date()) }
        val fingerprint = MessageDigest.getInstance("SHA-256").digest(roots[0].encoded)
            .joinToString("") { "%02x".format(it) }
        val trust = PinnedTrust(fingerprint)
        trust.checkServerTrusted(arrayOf(roots[0]), "RSA")
        assertThrows(CertificateException::class.java) { trust.checkServerTrusted(arrayOf(roots[1], roots[0]), "RSA") }
        assertThrows(CertificateException::class.java) { trust.checkServerTrusted(null, "RSA") }
    }

    @Test
    fun pairingRequiresTheExpectedPersonalDevice() {
        val deviceId = "A".repeat(26)
        fun api(id: String) = LanApi(endpoint) { request ->
            Response(request, 200, """{"token":"$token","id":"$id"}""")
        }
        assertEquals(deviceId, api(deviceId).pair(token, deviceId).deviceId)
        assertThrows(PairDenied::class.java) { api("B".repeat(26)).pair(token, deviceId) }
        assertThrows(PairDenied::class.java) { api(deviceId).pair(token, null) }
        assertThrows(PairDenied::class.java) { api("c".repeat(22)).pair(token, deviceId) }
    }

    @Test
    fun pairingPollAndReceiptMatchServerContract() {
        val responses = mutableListOf<Response>()
        val api = LanApi(endpoint) { request ->
            val response = when (request.path) {
                "/v1/pair" -> Response(request, 200, """{"token":"$token","id":"${"d".repeat(22)}"}""")
                "/v1/alarms" -> Response(request, 200, """{"alarms":[{"id":"$id","time":"2026-12-23T12:00:00Z",
                    "status":"unconfirmed","title":"Kritisch","service":"ssh","host":"test","account":"omit"}]}""")
                "/v1/received" -> Response(request, 204, "")
                else -> throw AssertionError()
            }
            responses.add(response)
            response
        }
        val code = "x".repeat(43)
        val session = api.pair(code, null)
        assertEquals(token, session.token)
        val first = api.alarms(session, false).single()
        assertEquals(id, first["id"])
        assertFalse(first.containsKey("account"))
        api.alarms(session, true)
        api.received(session, first.getValue("id"))
        assertEquals("POST", responses[0].requestMethod)
        assertEquals(code, JSONObject(responses[0].sent.toString()).getString("code"))
        assertNull(responses[0].getRequestProperty("Authorization"))
        assertEquals("wait=0", responses[1].url.query)
        assertEquals("wait=25", responses[2].url.query)
        assertEquals(id, JSONObject(responses[3].sent.toString()).getString("id"))
        for (r in responses) {
            assertFalse(r.instanceFollowRedirects)
            assertFalse(r.useCaches)
            assertTrue(r.closed)
            assertNotSame(HttpsURLConnection.getDefaultSSLSocketFactory(), r.sslSocketFactory)
        }
        for (r in responses.drop(1)) assertEquals("Bearer $token", r.getRequestProperty("Authorization"))
    }

    @Test
    fun onlyLocalTestsAreDelayedAndAllProbesAreUnambiguous() {
        for (critical in listOf(false, true)) {
            val local = AlarmNotice.deviceTest(critical)
            val remote = AlarmNotice.network(if (critical) "test_critical" else "test")
            assertEquals(5_000L, local.delayMs)
            assertEquals(0L, remote.delayMs)
            assertTrue(local.body.contains("Gerätetest"))
            assertTrue(remote.body.contains("Zentrale"))
            for (notice in listOf(local, remote)) {
                assertEquals(critical, notice.critical)
                assertTrue(notice.title.startsWith("TEST"))
                assertEquals(critical, notice.title.contains("Kritisch"))
                assertTrue(notice.body.contains("Kein echter Alarm"))
                assertFalse(notice.body.contains("GroupAlarm"))
            }
        }
        for (status in listOf("local", "local_notice")) {
            val real = AlarmNotice.network(status)
            assertEquals(status == "local", real.critical)
            assertEquals(0L, real.delayMs)
            assertFalse(real.title.contains("TEST"))
            assertTrue(real.body.contains("Zentrale"))
            assertFalse(real.body.contains("GroupAlarm"))
        }
        for (status in listOf("rejected", "unconfirmed")) {
            val real = AlarmNotice.network(status)
            assertTrue(real.critical)
            assertEquals(0L, real.delayMs)
            assertFalse(real.title.contains("TEST"))
            assertTrue(real.body.contains("GroupAlarm"))
        }
        assertThrows(IllegalArgumentException::class.java) { AlarmNotice.network("accepted") }
    }

    @Test
    fun networkProbesCanBePolledAndReceiptedLikeRealAlarms() {
        val receipts = mutableListOf<Response>()
        val statuses = listOf("local_notice", "local", "test", "test_critical", "unconfirmed", "rejected")
        val ids = statuses.indices.map { it.toString().repeat(24) }
        val rows = statuses.mapIndexed { i, status ->
            JSONObject().put("id", ids[i]).put("status", status).put("time", "2026-12-23T12:00:00Z")
                .put("title", "Probe").put("host", "station").put("service", "receiver")
        }
        val api = LanApi(endpoint) { request ->
            when (request.path) {
                "/v1/alarms" -> Response(request, 200, JSONObject().put("alarms", rows).toString())
                "/v1/received" -> Response(request, 204, "").also { receipts.add(it) }
                else -> throw AssertionError()
            }
        }
        val batch = api.alarms(login, true)
        assertEquals(statuses, batch.map { it.getValue("status") })
        for (entry in batch) api.received(login, entry.getValue("id"))
        assertEquals(ids, receipts.map { JSONObject(it.sent.toString()).getString("id") })
    }

    @Test
    fun failClosedOnDeniedRevokedRedirectedAndOversizedResponses() {
        fun api(status: Int, text: String = "") = LanApi(endpoint) { Response(it, status, text) }
        assertThrows(PairDenied::class.java) { api(401).pair(token, null) }
        assertThrows(Revoked::class.java) { api(401).alarms(login, true) }
        assertThrows(IOException::class.java) { api(302).alarms(login, true) }
        assertThrows(IOException::class.java) { api(200).received(login, id) }
        assertThrows(IOException::class.java) { api(200, "x".repeat(65537)).alarms(login, false) }
        assertThrows(IllegalArgumentException::class.java) { api(200).pair("$token/", null) }
        assertThrows(IllegalArgumentException::class.java) { api(200).received(login, "..") }
    }
}
