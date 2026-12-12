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
import android.content.pm.ServiceInfo
import android.app.Service
import android.media.MediaCodecList
import android.os.IBinder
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
import io.livekit.android.room.track.VideoCodec
import io.livekit.android.room.track.VideoPreset169
import livekit.org.webrtc.RtpParameters
import io.livekit.android.room.track.VideoEncoding
import io.livekit.android.room.track.CameraPosition
import io.livekit.android.webrtc.CustomVideoEncoderFactory
import io.livekit.android.room.track.screencapture.ScreenCaptureParams
import io.livekit.android.room.track.screencapture.ScreenCaptureService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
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
    const val NOTIF_ID = 7301
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    private var room: Room? = null
    private var job: Job? = null
    private var gameAudio: ScreenAudioCapturer? = null
    @Volatile var streamId: String? = null
        private set
    private var appKey: String? = null
    private var title = ""
    private var startedAt = 0L
    private var camOn = false
    private var camAsked = false
    /** The live notification (shared by the screen and camera services). */
    var currentNotification: Notification? = null
        private set

    val isLive get() = room != null

    fun hasMic(c: Context) = ContextCompat.checkSelfPermission(c, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
    fun hasCamera(c: Context) = ContextCompat.checkSelfPermission(c, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED

    /**
     * The format the phone's video chip can compress (sharp and cool even while
     * a game runs). VP8 when the chip has it, else H.264, else VP8 in software.
     */
    private fun bestCodec(): String {
        try {
            val hwVp8 = MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.any { ci ->
                ci.isEncoder && ci.supportedTypes.any { it.equals("video/x-vnd.on2.vp8", true) } &&
                    (if (Build.VERSION.SDK_INT >= 29) ci.isHardwareAccelerated else !ci.name.startsWith("OMX.google.") && !ci.name.startsWith("c2.android."))
            }
            if (hwVp8) return VideoCodec.VP8.codecName
            val h264 = CustomVideoEncoderFactory(null, true, false).supportedCodecs.any { it.name.equals("H264", true) }
            if (h264) return VideoCodec.H264.codecName
        } catch (_: Throwable) {}
        return VideoCodec.VP8.codecName
    }

    /** Connects and publishes. done(null) when live, or done("reason") on failure. */
    fun start(c: Context, url: String, token: String, projection: Intent, id: String, key: String, title: String, camera: Boolean, done: (String?) -> Unit) {
        val app = c.applicationContext
        if (isLive) {
            if (streamId == id) { done(null); return }
            stop(app, notifyServer = true)
        }
        streamId = id; appKey = key; this.title = title; startedAt = System.currentTimeMillis(); camOn = false; camAsked = camera
        val codec = bestCodec()
        val r = LiveKit.create(app, RoomOptions(
            adaptiveStream = false,
            dynacast = true,
            // HD (720p) at 30 fps, ~1.5 Mbps. Full HD at 2.5 Mbps was more than
            // most phone data connections can send while a game runs, and made
            // the phone hot, so the stream lagged. Smooth first: when the phone
            // or the network struggles, it lowers sharpness, not the frame rate.
            // One light 360p copy for viewers on weak networks.
            screenShareTrackCaptureDefaults = LocalVideoTrackOptions(isScreencast = true, captureParams = VideoCaptureParameter(1280, 720, 30)),
            screenShareTrackPublishDefaults = VideoTrackPublishDefaults(
                videoEncoding = VideoEncoding(1_500_000, 30), simulcast = true, videoCodec = codec,
                simulcastLayers = listOf(VideoPreset169.H360),
                degradationPreference = RtpParameters.DegradationPreference.MAINTAIN_FRAMERATE,
            ),
            // Face camera: a small bubble, so it stays light.
            videoTrackCaptureDefaults = LocalVideoTrackOptions(position = CameraPosition.FRONT, captureParams = VideoCaptureParameter(640, 480, 24)),
            videoTrackPublishDefaults = VideoTrackPublishDefaults(videoEncoding = VideoEncoding(500_000, 24), simulcast = false, videoCodec = codec),
        ))
        room = r
        // Swiping CrestArena away from recent apps ends the stream.
        try { app.startService(Intent(app, LiveGuardService::class.java)) } catch (_: Throwable) {}
        job = scope.launch {
            try {
                r.connect(url, token)
                currentNotification = notification(app)
                r.localParticipant.setScreenShareEnabled(true, ScreenCaptureParams(projection, NOTIF_ID, currentNotification) {
                    scope.launch { stop(app, notifyServer = true) } // the player stopped it from Android's own controls
                })
                if (hasMic(app)) {
                    r.localParticipant.setMicrophoneEnabled(true)
                    if (Build.VERSION.SDK_INT >= 29) attachGameAudio(r)
                }
                if (camera && hasCamera(app)) setCamera(app, true)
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

    /** Face camera on/off (Go live → Both, and the notification's button). */
    fun setCamera(c: Context, on: Boolean) {
        val r = room ?: return
        val app = c.applicationContext
        scope.launch {
            try {
                // Android only lets the camera run behind a game from a camera service.
                if (on) ContextCompat.startForegroundService(app, Intent(app, CamService::class.java))
                r.localParticipant.setCameraEnabled(on)
                camOn = on
            } catch (_: Throwable) { camOn = false }
            currentNotification = notification(app)
            app.getSystemService(NotificationManager::class.java)?.notify(NOTIF_ID, currentNotification)
        }
    }

    fun toggleCamera(c: Context) = setCamera(c, !camOn)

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
        // Stop each thing that records (screen, microphone, camera) before
        // leaving, so Android's "recording your screen" icon goes away at once.
        val lp = r.localParticipant
        for (src in listOf(Track.Source.SCREEN_SHARE, Track.Source.MICROPHONE, Track.Source.CAMERA)) {
            try { lp.getTrackPublication(src)?.track?.stop() } catch (_: Throwable) {}
        }
        scope.launch {
            withTimeoutOrNull(3000) {
                try { lp.setScreenShareEnabled(false) } catch (_: Throwable) {}
                try { lp.setMicrophoneEnabled(false) } catch (_: Throwable) {}
                try { lp.setCameraEnabled(false) } catch (_: Throwable) {}
            }
            try { r.disconnect() } catch (_: Throwable) {}
            try { r.release() } catch (_: Throwable) {}
        }
        c.stopService(Intent(c, ScreenCaptureService::class.java))
        c.stopService(Intent(c, LiveGuardService::class.java))
        c.stopService(Intent(c, CamService::class.java))
        camOn = false; camAsked = false; currentNotification = null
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

    private fun notification(c: Context): Notification {
        val id = streamId ?: ""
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
        val cam = PendingIntent.getBroadcast(c, NOTIF_ID + 1, Intent(c, LiveStopReceiver::class.java).putExtra("camera", true), flags)
        return NotificationCompat.Builder(c, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("You're live")
            .setContentText(if (title.isBlank()) "Your screen is streaming on CrestArena" else "“$title” · your screen is streaming")
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setUsesChronometer(true)
            .setWhen(startedAt)
            .setColor(0xFF19E68C.toInt())
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setContentIntent(open)
            .addAction(0, "Stop streaming", stop)
            .apply { if (camAsked && hasCamera(c)) addAction(0, if (camOn) "Hide camera" else "Show camera", cam) }
            .build()
    }
}

/** "Stop streaming" and "Hide/Show camera" in the live notification. */
class LiveStopReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, intent: Intent) {
        val camera = intent.getBooleanExtra("camera", false)
        ContextCompat.getMainExecutor(c).execute {
            if (camera) LiveStream.toggleCamera(c) else LiveStream.stop(c, notifyServer = true)
        }
    }
}

/** Keeps the face camera allowed while the player is in their game (Android rule). */
class CamService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val n = LiveStream.currentNotification
        if (n == null) { stopSelf(); return START_NOT_STICKY }
        try {
            if (Build.VERSION.SDK_INT >= 30) startForeground(LiveStream.NOTIF_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_CAMERA)
            else startForeground(LiveStream.NOTIF_ID, n)
        } catch (_: Throwable) { stopSelf() }
        return START_NOT_STICKY
    }
}

/**
 * Runs while live. Android calls onTaskRemoved when the player swipes
 * CrestArena away from recent apps: that means "quit", so the stream ends
 * (before, the screen kept streaming with the app closed).
 */
class LiveGuardService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (!LiveStream.isLive) stopSelf()
        return START_NOT_STICKY
    }
    override fun onTaskRemoved(rootIntent: Intent?) {
        LiveStream.stop(applicationContext, notifyServer = true)
        stopSelf()
        super.onTaskRemoved(rootIntent)
    }
}
