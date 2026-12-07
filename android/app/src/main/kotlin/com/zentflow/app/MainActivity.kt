package com.zentflow.app

import android.annotation.SuppressLint
import android.content.Intent
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import java.io.File

class MainActivity : AppCompatActivity() {

    private lateinit var webView: WebView
    private var filePathCallback: ValueCallback<Array<Uri>>? = null
    private var connectivityManager: ConnectivityManager? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    private val safFilePicker = registerForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val cb = filePathCallback
        filePathCallback = null
        if (cb != null) {
            cb.onReceiveValue(uris.toTypedArray())
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        startTransferForegroundService()
        registerNetworkMonitor()

        val dataDir = File(filesDir, "zentflow").apply { mkdirs() }
        val downloadDir = File(getExternalFilesDir(android.os.Environment.DIRECTORY_DOWNLOADS), "ZentFlow").apply { mkdirs() }

        webView = WebView(this).apply {
            setBackgroundColor(0xFF09090B.toInt())
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.allowFileAccess = true
            settings.mixedContentMode = WebSettings.MIXED_CONTENT_ALWAYS_ALLOW
            webViewClient = WebViewClient()
            webChromeClient = object : WebChromeClient() {
                override fun onShowFileChooser(
                    webView: WebView?,
                    filePathCallback: ValueCallback<Array<Uri>>?,
                    fileChooserParams: FileChooserParams?
                ): Boolean {
                    this@MainActivity.filePathCallback?.onReceiveValue(null)
                    this@MainActivity.filePathCallback = filePathCallback
                    return try {
                        safFilePicker.launch(arrayOf("*/*"))
                        true
                    } catch (_: Exception) {
                        this@MainActivity.filePathCallback = null
                        false
                    }
                }
            }
            addJavascriptInterface(NativeStorageBridge(this@MainActivity, dataDir, downloadDir), "ZentFlowAndroid")
        }

        setContentView(webView)
        val startUrl = savedInstanceState?.getString("current_url") ?: "http://127.0.0.1:45820/"
        webView.loadUrl(startUrl)
    }

    private fun startTransferForegroundService() {
        val intent = Intent(this, ZentFlowService::class.java)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            ContextCompat.startForegroundService(this, intent)
        } else {
            startService(intent)
        }
    }

    private fun registerNetworkMonitor() {
        val cm = getSystemService(ConnectivityManager::class.java) ?: return
        connectivityManager = cm
        val cb = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                runOnUiThread {
                    webView.evaluateJavascript("window.dispatchEvent(new Event('zentflow-network-ready'));", null)
                }
            }

            override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
                runOnUiThread {
                    webView.evaluateJavascript("window.dispatchEvent(new Event('zentflow-network-changed'));", null)
                }
            }
        }
        networkCallback = cb
        val req = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .build()
        cm.registerNetworkCallback(req, cb)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        if (::webView.isInitialized) {
            outState.putString("current_url", webView.url ?: "http://127.0.0.1:45820/")
        }
    }

    override fun onDestroy() {
        networkCallback?.let { cb ->
            try {
                connectivityManager?.unregisterNetworkCallback(cb)
            } catch (_: Exception) {
            }
        }
        if (::webView.isInitialized) {
            webView.destroy()
        }
        super.onDestroy()
    }
}

class NativeStorageBridge(
    private val activity: MainActivity,
    private val dataDir: File,
    private val downloadDir: File
) {
    @android.webkit.JavascriptInterface
    fun getPathsJson(): String {
        return """{"dataDir":"${dataDir.absolutePath}","downloadDir":"${downloadDir.absolutePath}","platform":"android"}"""
    }

    @android.webkit.JavascriptInterface
    fun openDocumentPicker() {
        activity.runOnUiThread {
            // Triggered via file chooser or SAF intent
        }
    }
}
