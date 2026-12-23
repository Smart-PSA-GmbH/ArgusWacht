// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import android.view.WindowManager
import android.widget.Button
import com.google.zxing.BarcodeFormat
import com.journeyapps.barcodescanner.CameraPreview
import com.journeyapps.barcodescanner.DecoratedBarcodeView
import com.journeyapps.barcodescanner.DefaultDecoderFactory

// The camera frame, QR contents and temporary claim stay inside this app.
class ScanActivity : Activity() {
    companion object {
        const val VALUE = "invitation"
        const val DENIED = RESULT_FIRST_USER
        const val FAILED = RESULT_FIRST_USER + 1
        private const val CAMERA = 7415
    }

    private lateinit var scanner: DecoratedBarcodeView
    private var resumed = false
    private var scanning = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        setContentView(R.layout.scan)
        findViewById<Button>(R.id.cancel_scan).setOnClickListener { finish() }
        scanner = findViewById(R.id.scanner)
        scanner.setStatusText("")
        scanner.barcodeView.decoderFactory = DefaultDecoderFactory(listOf(BarcodeFormat.QR_CODE))
        scanner.barcodeView.addStateListener(object : CameraPreview.StateListener {
            override fun previewSized() {}
            override fun previewStarted() {}
            override fun previewStopped() {}
            override fun cameraClosed() {}
            override fun cameraError(error: Exception) {
                if (scanning && !isFinishing) {
                    setResult(FAILED)
                    finish()
                }
            }
        })
        if (!permitted() && savedInstanceState == null) {
            requestPermissions(arrayOf(Manifest.permission.CAMERA), CAMERA)
        }
    }

    private fun permitted() = checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED

    override fun onRequestPermissionsResult(code: Int, permissions: Array<out String>, results: IntArray) {
        super.onRequestPermissionsResult(code, permissions, results)
        if (code != CAMERA) return
        if (!permitted()) {
            setResult(DENIED)
            finish()
        } else startCamera()
    }

    private fun startCamera() {
        if (!resumed || !permitted() || scanning || isFinishing) return
        scanning = true
        scanner.decodeSingle { qr ->
            if (scanning && !isFinishing) {
                val text = qr.text.orEmpty().take(513)
                setResult(RESULT_OK, Intent().putExtra(VALUE, text))
                finish()
            }
        }
        scanner.resume()
    }

    override fun onResume() {
        super.onResume()
        resumed = true
        startCamera()
    }

    override fun onPause() {
        resumed = false
        scanning = false
        scanner.barcodeView.stopDecoding()
        scanner.pause()
        super.onPause()
    }
}
