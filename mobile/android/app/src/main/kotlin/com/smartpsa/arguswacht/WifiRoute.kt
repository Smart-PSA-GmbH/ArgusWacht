// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import java.io.Closeable
import java.io.IOException
import java.net.Proxy
import java.net.URL
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import javax.net.ssl.HttpsURLConnection

// Do not require INTERNET or VALIDATED. Android may prefer cellular data
// as its default route precisely when the station's uplink is down.
internal class WifiRoute(context: Context, private val lost: () -> Unit = {}) : Closeable {
    private val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
    private val first = CountDownLatch(1)
    @Volatile private var network: Network? = null
    @Volatile private var closed = false
    @Volatile private var connection: HttpsURLConnection? = null

    private val observer = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(link: Network) {
            network = link
            first.countDown()
        }

        override fun onLost(link: Network) {
            if (link == network) {
                network = null
                lost()
            }
        }
    }

    init {
        val request = NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()
        cm.registerNetworkCallback(request, observer)
    }

    fun open(url: URL): HttpsURLConnection {
        first.await(3, TimeUnit.SECONDS)
        val link = network ?: throw IOException()
        val result = link.openConnection(url, Proxy.NO_PROXY) as HttpsURLConnection
        connection = result
        if (closed) throw IOException()
        return result
    }

    fun cancel() {
        closed = true
        first.countDown()
        connection?.disconnect()
    }

    override fun close() {
        cm.unregisterNetworkCallback(observer)
        cancel()
    }
}
