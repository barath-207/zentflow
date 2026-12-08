package com.zentflow.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Intent
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import com.zentflow.bridge.mobile.Mobile
import java.io.File
import java.util.concurrent.Executors

class ZentFlowService : Service() {
    private var multicastLock: WifiManager.MulticastLock? = null
    private val engineExecutor = Executors.newSingleThreadExecutor()

    override fun onCreate() {
        super.onCreate()
        createNotificationChannel()
        acquireMulticastLock()
        startForeground(NOTIFICATION_ID, buildNotification("Starting transfer engine…"))
        engineExecutor.execute {
            try {
                val dataDir = File(filesDir, "zentflow").apply { mkdirs() }
                val downloads = File(getExternalFilesDir(android.os.Environment.DIRECTORY_DOWNLOADS), "ZentFlow").apply { mkdirs() }
                Mobile.setLocalAddress(getWifiIpv4Address())
                Mobile.startNode(dataDir.absolutePath, downloads.absolutePath, Build.MODEL ?: "Android", 45820)
                updateNotification("ZentFlow is ready for transfers")
            } catch (error: Throwable) {
                updateNotification("Startup failed: ${error.message ?: error.javaClass.simpleName}")
            }
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int = START_STICKY
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        engineExecutor.execute {
            try { Mobile.stopNode() } catch (_: Throwable) {}
        }
        engineExecutor.shutdown()
        releaseMulticastLock()
        super.onDestroy()
    }

    private fun updateNotification(message: String) {
        val manager = getSystemService(NotificationManager::class.java)
        manager?.notify(NOTIFICATION_ID, buildNotification(message))
    }

    @Suppress("DEPRECATION")
    private fun getWifiIpv4Address(): String {
        val wifi = applicationContext.getSystemService(WifiManager::class.java) ?: return ""
        val address = wifi.connectionInfo?.ipAddress ?: 0
        if (address == 0) return ""
        return listOf(
            address and 0xff,
            (address shr 8) and 0xff,
            (address shr 16) and 0xff,
            (address shr 24) and 0xff
        ).joinToString(".")
    }

    private fun acquireMulticastLock() {
        val wifi = applicationContext.getSystemService(WifiManager::class.java) ?: return
        multicastLock = wifi.createMulticastLock("ZentFlowDiscoveryLock").apply {
            setReferenceCounted(false)
            acquire()
        }
    }

    private fun releaseMulticastLock() {
        multicastLock?.let { if (it.isHeld) it.release() }
        multicastLock = null
    }

    private fun createNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel = NotificationChannel(CHANNEL_ID, "ZentFlow Transfers", NotificationManager.IMPORTANCE_LOW)
            channel.description = "Background LAN discovery and file transfer notifications"
            getSystemService(NotificationManager::class.java)?.createNotificationChannel(channel)
        }
    }

    private fun buildNotification(message: String): Notification =
        NotificationCompat.Builder(this, CHANNEL_ID)
            .setContentTitle("ZentFlow 2.0")
            .setContentText(message)
            .setSmallIcon(android.R.drawable.stat_sys_upload_done)
            .setOngoing(true)
            .build()

    companion object {
        const val CHANNEL_ID = "zentflow_transfers"
        const val NOTIFICATION_ID = 2048
    }
}
