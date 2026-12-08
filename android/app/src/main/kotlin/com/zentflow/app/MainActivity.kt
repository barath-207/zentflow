package com.zentflow.app

import android.annotation.SuppressLint
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.Executors

class MainActivity : AppCompatActivity() {
    private lateinit var webView: WebView
    private lateinit var statusView: TextView
    private lateinit var retryButton: Button
    private lateinit var loadingLayout: LinearLayout
    private var filePathCallback: ValueCallback<Array<Uri>>? = null
    private val startupExecutor = Executors.newSingleThreadExecutor()

    private val safFilePicker = registerForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        val callback = filePathCallback
        filePathCallback = null
        callback?.onReceiveValue(uris.toTypedArray())
    }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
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
                override fun onShowFileChooser(view: WebView?, callback: ValueCallback<Array<Uri>>?, params: FileChooserParams?): Boolean {
                    filePathCallback?.onReceiveValue(null)
                    filePathCallback = callback
                    return try { safFilePicker.launch(arrayOf("*/*")); true }
                    catch (_: Exception) { filePathCallback = null; false }
                }
            }
            addJavascriptInterface(NativeStorageBridge(this@MainActivity, dataDir, downloadDir), "ZentFlowAndroid")
            visibility = View.GONE
        }

        statusView = TextView(this).apply {
            text = "Starting ZentFlow engine…"
            textSize = 16f
            setTextColor(0xFFFFFFFF.toInt())
            gravity = Gravity.CENTER
        }
        retryButton = Button(this).apply {
            text = "Retry"
            setOnClickListener { startEngineAndLoad() }
        }
        loadingLayout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(32, 32, 32, 32)
            setBackgroundColor(0xFF09090B.toInt())
            addView(statusView)
            addView(retryButton)
        }
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(0xFF09090B.toInt())
            addView(loadingLayout, LinearLayout.LayoutParams(-1, -1))
            addView(webView, LinearLayout.LayoutParams(-1, -1))
        }
        // Android 15+ edge-to-edge can place WebView content underneath the
        // status/navigation bars. Apply only system-bar insets to the root;
        // the web UI itself and its styling remain unchanged.
        ViewCompat.setOnApplyWindowInsetsListener(root) { view, windowInsets ->
            val systemBars = windowInsets.getInsets(WindowInsetsCompat.Type.systemBars())
            view.setPadding(systemBars.left, systemBars.top, systemBars.right, systemBars.bottom)
            windowInsets
        }
        setContentView(root)
        startTransferForegroundService()
        startEngineAndLoad()
    }

    private fun startTransferForegroundService() {
        val intent = Intent(this, ZentFlowService::class.java)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) ContextCompat.startForegroundService(this, intent)
        else startService(intent)
    }

    private fun startEngineAndLoad() {
        retryButton.isEnabled = false
        statusView.text = "Starting local transfer server…"
        loadingLayout.visibility = View.VISIBLE
        webView.visibility = View.GONE
        startupExecutor.execute {
            val deadline = System.currentTimeMillis() + 45_000
            var lastError = "The embedded Go server has not responded yet."
            while (!isFinishing && System.currentTimeMillis() < deadline) {
                try {
                    val connection = URL("http://127.0.0.1:45820/api/v1/health").openConnection() as HttpURLConnection
                    connection.connectTimeout = 1200
                    connection.readTimeout = 1200
                    connection.requestMethod = "GET"
                    val code = connection.responseCode
                    connection.disconnect()
                    if (code == 200) {
                        runOnUiThread {
                            if (!isFinishing) {
                                loadingLayout.visibility = View.GONE
                                webView.visibility = View.VISIBLE
                                webView.loadUrl("http://127.0.0.1:45820/")
                            }
                        }
                        return@execute
                    }
                    lastError = "Server responded with HTTP $code."
                } catch (error: Exception) {
                    lastError = error.message ?: error.javaClass.simpleName
                }
                Thread.sleep(500)
            }
            runOnUiThread {
                if (!isFinishing) {
                    statusView.text = "ZentFlow could not start. $lastError"
                    retryButton.isEnabled = true
                }
            }
        }
    }

    override fun onDestroy() {
        startupExecutor.shutdownNow()
        if (::webView.isInitialized) webView.destroy()
        super.onDestroy()
    }
}

class NativeStorageBridge(
    private val activity: MainActivity,
    private val dataDir: File,
    private val downloadDir: File
) {
    @android.webkit.JavascriptInterface
    fun getPathsJson(): String =
        """{"dataDir":"${dataDir.absolutePath}","downloadDir":"${downloadDir.absolutePath}","platform":"android"}"""

    @android.webkit.JavascriptInterface
    fun openDocumentPicker() { activity.runOnUiThread { } }
}
