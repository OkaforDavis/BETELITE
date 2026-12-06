package com.crestarena.app

import android.app.Notification
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.util.concurrent.TimeUnit

/**
 * Backup for phones without Google services: keeps a connection open to
 * crestarena.com and shows notifications that arrive on it. Android needs a
 * small permanent "connected" notification for this.
 */
class BackupService : Service() {
    private val client = OkHttpClient.Builder()
        .pingInterval(30, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .build()
    private var socket: WebSocket? = null
    private val handler = Handler(Looper.getMainLooper())
    private var backoff = 2_000L
    private var stopped = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val n: Notification = NotificationCompat.Builder(this, Notifier.CH_CONN)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("CrestArena alerts are on")
            .setContentText("Keeping a connection open so you never miss a match or message.")
            .setContentIntent(open)
            .setOngoing(true)
            .setPriority(NotificationCompat.PRIORITY_MIN)
            .build()
        try {
            ServiceCompat.startForeground(this, 7, n,
                if (Build.VERSION.SDK_INT >= 34) ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING else 0)
        } catch (e: Exception) {
            stopSelf()
            return START_NOT_STICKY
        }
        stopped = false
        if (socket == null) connect()
        return START_STICKY
    }

    private fun connect() {
        val key = Prefs.socketKey(this) ?: run { stopSelf(); return }
        val req = Request.Builder().url(BuildConfig.SITE.replace("https://", "wss://") + "/ws/device?key=" + key).build()
        socket = client.newWebSocket(req, object : WebSocketListener() {
            override fun onOpen(ws: WebSocket, response: Response) { backoff = 2_000L }
            override fun onMessage(ws: WebSocket, text: String) {
                try { Notifier.show(this@BackupService, Notifier.fromJson(text)) } catch (_: Exception) {}
            }
            override fun onClosing(ws: WebSocket, code: Int, reason: String) {
                ws.close(1000, null)
                if (code == 4001) { // the key was removed (signed out elsewhere)
                    Prefs.setSocketKey(this@BackupService, null)
                    handler.post { stopSelf() }
                }
            }
            override fun onClosed(ws: WebSocket, code: Int, reason: String) { retry() }
            override fun onFailure(ws: WebSocket, t: Throwable, response: Response?) { retry() }
        })
    }

    private fun retry() {
        socket = null
        if (stopped || Prefs.socketKey(this) == null) return
        handler.postDelayed({ if (!stopped && socket == null) connect() }, backoff)
        backoff = (backoff * 2).coerceAtMost(60_000L)
    }

    override fun onDestroy() {
        stopped = true
        socket?.close(1000, null)
        socket = null
        super.onDestroy()
    }

    companion object {
        fun start(c: Context) {
            try {
                val i = Intent(c, BackupService::class.java)
                if (Build.VERSION.SDK_INT >= 26) c.startForegroundService(i) else c.startService(i)
            } catch (_: Exception) {
                // Android may refuse to start it from the background; the app retries when opened.
            }
        }
        fun stop(c: Context) = c.stopService(Intent(c, BackupService::class.java))
    }
}
