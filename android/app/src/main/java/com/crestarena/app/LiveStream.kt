package com.crestarena.app

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import io.livekit.android.LiveKit
import io.livekit.android.RoomOptions
import io.livekit.android.audio.ScreenAudioCapturer
import io.livekit.android.events.RoomEvent
import io.livekit.android.events.collect
import io.livekit.android.room.Room
import io.livekit.android.room.participant.VideoTrackPublishDefaults
import io.livekit.android.room.track.LocalAudioTrack
import io.livekit.android.room.track.LocalVideoTrack
import io.livekit.android.room.track.LocalVideoTrackOptions
import io.livekit.android.room.track.Track
import io.livekit.android.room.track.VideoCaptureParameter
import io.livekit.android.room.track.VideoEncoding
import io.livekit.android.room.track.screencapture.ScreenCaptureParams
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL

/**
 * Streams the phone's screen (plus microphone and, on Android 10+, the game's
 * sound) to a CrestArena live stream. Phone browsers and web views can't share
 * the screen, so the app does it with LiveKit, the same service the website uses.
 * It keeps going while the player is in their game; "Stop" is in the notification.
 */
object LiveStream {
    const val CHANNEL = "live_v1"
    private const val NOTIF_ID = 7301
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    private var room: Room? = null
    private var job: Job? = null
    private var gameAudio: ScreenAudioCapturer? = null
    @Volatile var streamId: String? = null
        private set
    private var appKey: String? = null

    val isLive get() = room != null

    fun hasMic(c: Context) = ContextCompat.checkSelfPermission(c, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED

    /** Connects and publishes. done(null) when live, or done("reason") on failure. */
    fun start(c: Context, url: String, token: String, projection: Intent, id: String, key: String, title: String, done: (String?) -> Unit) {
        val app = c.applicationContext
        if (isLive) {
            if (streamId == id) { done(null); return }
            stop(app, notifyServer = true)
        }
        streamId = id; appKey = key
        val r = LiveKit.create(app, RoomOptions(
            adaptiveStream = false,
            dynacast = true,
            // 720p at 30 fps: smooth for games, light enough for mobile data.
            screenShareTrackCaptureDefaults = LocalVideoTrackOptions(isScreencast = true, captureParams = VideoCaptureParameter(1280, 720, 30)),
            screenShareTrackPublishDefaults = VideoTrackPublishDefaults(videoEncoding = VideoEncoding(1_700_000, 30), simulcast = true),
        ))
        room = r
        job = scope.launch {
            try {
                r.connect(url, token)
                r.localParticipant.setScreenShareEnabled(true, ScreenCaptureParams(projection, NOTIF_ID, notification(app, title, id)) {
                    scope.launch { stop(app, notifyServer = true) } // the player stopped it from Android's own controls
                })
                if (hasMic(app)) {
                    r.localParticipant.setMicrophoneEnabled(true)
                    if (Build.VERSION.SDK_INT >= 29) attachGameAudio(r)
                }
                done(null)
                r.events.collect { e ->
                    if (e is RoomEvent.Disconnected && room === r) stop(app, notifyServer = true)
                }
            } catch (e: Throwable) {
                if (room === r) stop(app, notifyServer = false)
                done(e.message ?: "Couldn't start the stream. Check your connection and try again.")
            }
        }
    }

    /** The game's own sound, mixed under the microphone (games that allow it). */
    @android.annotation.SuppressLint("MissingPermission", "NewApi")
    private fun attachGameAudio(r: Room) {
        try {
            val screen = r.localParticipant.getTrackPublication(Track.Source.SCREEN_SHARE)?.track as? LocalVideoTrack ?: return
            val mic = r.localParticipant.getTrackPublication(Track.Source.MICROPHONE)?.track as? LocalAudioTrack ?: return
            val cap = ScreenAudioCapturer.createFromScreenShareTrack(screen) ?: return
            cap.gain = 0.6f // keep the player's voice clear over the game
            mic.setAudioBufferCallback(cap)
            gameAudio = cap
        } catch (_: Throwable) { /* game sound is a bonus; the stream still works */ }
    }

    fun stop(c: Context, notifyServer: Boolean) {
        val r = room ?: return
        room = null
        val id = streamId; val key = appKey
        streamId = null; appKey = null
        job?.cancel(); job = null
        try { (r.localParticipant.getTrackPublication(Track.Source.MICROPHONE)?.track as? LocalAudioTrack)?.setAudioBufferCallback(null) } catch (_: Throwable) {}
        gameAudio?.releaseAudioResources(); gameAudio = null
        try { r.disconnect() } catch (_: Throwable) {}
        try { r.release() } catch (_: Throwable) {}
        c.getSystemService(NotificationManager::class.java)?.cancel(NOTIF_ID)
        if (notifyServer && id != null && key != null) Thread {
            try {
                val conn = URL("${BuildConfig.SITE}/api/streams/$id/end-app").openConnection() as HttpURLConnection
                conn.requestMethod = "POST"; conn.connectTimeout = 10000; conn.readTimeout = 10000; conn.doOutput = true
                conn.setRequestProperty("Content-Type", "application/json")
                conn.outputStream.use { it.write(JSONObject().put("key", key).toString().toByteArray()) }
                conn.responseCode
            } catch (_: Exception) {}
        }.start()
        MainActivity.current?.get()?.let { a ->
            a.runOnUiThread { a.web.evaluateJavascript("window.__crestNative&&window.__crestNative.event&&window.__crestNative.event('live_stopped',${JSONObject.quote(id ?: "")})", null) }
        }
    }

    private fun notification(c: Context, title: String, id: String): Notification {
        if (Build.VERSION.SDK_INT >= 26) {
            c.getSystemService(NotificationManager::class.java).createNotificationChannel(
                NotificationChannel(CHANNEL, "Live streaming", NotificationManager.IMPORTANCE_LOW).apply {
                    description = "Shows while you're streaming your screen"
                    setShowBadge(false)
                })
        }
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        val open = PendingIntent.getActivity(c, NOTIF_ID, Intent(c, MainActivity::class.java).putExtra("url", "/watch/$id").addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP), flags)
        val stop = PendingIntent.getBroadcast(c, NOTIF_ID, Intent(c, LiveStopReceiver::class.java), flags)
        return NotificationCompat.Builder(c, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("You're live")
            .setContentText(if (title.isBlank()) "Your screen is streaming on CrestArena" else "“$title” · your screen is streaming")
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setUsesChronometer(true)
            .setWhen(System.currentTimeMillis())
            .setColor(0xFF19E68C.toInt())
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setContentIntent(open)
            .addAction(0, "Stop streaming", stop)
            .build()
    }
}

/** "Stop streaming" in the live notification. */
class LiveStopReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, intent: Intent) {
        ContextCompat.getMainExecutor(c).execute { LiveStream.stop(c, notifyServer = true) }
    }
}
