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
import android.os.PowerManager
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
import livekit.org.webrtc.RtpParameters
import livekit.org.webrtc.RtpSender
import livekit.org.webrtc.VideoSource
import io.livekit.android.room.track.VideoEncoding
import io.livekit.android.room.track.CameraPosition
import io.livekit.android.room.track.screencapture.ScreenCaptureParams
import io.livekit.android.room.track.screencapture.ScreenCaptureService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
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
     * Which formats the phone's video chip can compress, by the same rules
     * WebRTC uses to accept a chip (so we never pick a format that then
     * quietly falls back to the main processor, which heats the phone).
     * Android 10+: any hardware encoder. Older: only Qualcomm / Exynos (/ Intel for VP8).
     */
    private fun hwEncoders(): Pair<Boolean, Boolean> {
        var h264 = false; var vp8 = false
        try {
            for (ci in MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos) {
                if (!ci.isEncoder) continue
                val n = ci.name
                fun hw(legacy: List<String>) = if (Build.VERSION.SDK_INT >= 29) ci.isHardwareAccelerated else legacy.any { n.startsWith(it) }
                if (ci.supportedTypes.any { it.equals("video/avc", true) } && hw(listOf("OMX.qcom.", "OMX.Exynos."))) h264 = true
                if (ci.supportedTypes.any { it.equals("video/x-vnd.on2.vp8", true) } && hw(listOf("OMX.qcom.", "OMX.Exynos.", "OMX.Intel."))) vp8 = true
            }
        } catch (_: Throwable) {}
        return h264 to vp8
    }

    /** The phone's full screen size in pixels (long side, short side). */
    private fun screenSize(c: Context): Pair<Int, Int> {
        val dm = android.util.DisplayMetrics()
        try {
            @Suppress("DEPRECATION")
            c.getSystemService(android.hardware.display.DisplayManager::class.java).getDisplay(android.view.Display.DEFAULT_DISPLAY).getRealMetrics(dm)
        } catch (_: Throwable) { return 1920 to 1080 }
        return maxOf(dm.widthPixels, dm.heightPixels) to minOf(dm.widthPixels, dm.heightPixels)
    }

    private fun isPortrait(c: Context): Boolean {
        val dm = android.util.DisplayMetrics()
        return try {
            @Suppress("DEPRECATION")
            c.getSystemService(android.hardware.display.DisplayManager::class.java).getDisplay(android.view.Display.DEFAULT_DISPLAY).getRealMetrics(dm)
            dm.heightPixels > dm.widthPixels
        } catch (_: Throwable) { false }
    }

    /** Android's heat level (0 none .. 6 shutdown); 0 before Android 10. */
    private fun thermal(c: Context) = if (Build.VERSION.SDK_INT >= 29)
        try { c.getSystemService(PowerManager::class.java).currentThermalStatus } catch (_: Throwable) { 0 } else 0

    /** Latest stream health, for the page ("Stream health") and the server log. */
    @Volatile var health: String = "{}"
        private set
    private var monitor: Job? = null

    /** Connects and publishes. done(null) when live, or done("reason") on failure. */
    fun start(c: Context, url: String, token: String, projection: Intent, id: String, key: String, title: String, camera: Boolean, done: (String?) -> Unit) {
        val app = c.applicationContext
        if (isLive) {
            if (streamId == id) { done(null); return }
            stop(app, notifyServer = true)
        }
        streamId = id; appKey = key; this.title = title; startedAt = System.currentTimeMillis(); camOn = false; camAsked = camera
        val (hwH264, hwVp8) = hwEncoders()
        val choice = StreamPlan.chooseCodec(hwH264, hwVp8)
        val (sl, ss) = screenSize(app)
        val first = StreamPlan.plan(StreamPlan.Input(sl, ss, choice.codec, choice.hardware, thermal(app), 0, "none", camera, -1, 0))
        val codec = if (choice.codec == StreamPlan.Codec.H264) VideoCodec.H264.codecName else VideoCodec.VP8.codecName
        val r = LiveKit.create(app, RoomOptions(
            adaptiveStream = false,
            dynacast = true,
            // The size, frame rate and data rate come from StreamPlan, and are
            // adjusted every few seconds to the phone's heat and the network.
            // Same shape as the screen (no black bars). One copy only: a second
            // smaller copy meant a second encoder running beside the game.
            // Smooth first: under strain it lowers sharpness, not the frame rate.
            screenShareTrackCaptureDefaults = LocalVideoTrackOptions(isScreencast = true, captureParams = VideoCaptureParameter(first.width, first.height, first.fps)),
            screenShareTrackPublishDefaults = VideoTrackPublishDefaults(
                videoEncoding = VideoEncoding(first.kbps * 1000, first.fps), simulcast = false, videoCodec = codec,
                degradationPreference = RtpParameters.DegradationPreference.MAINTAIN_FRAMERATE,
            ),
            // Face camera: a small bubble, so it stays light.
            videoTrackCaptureDefaults = LocalVideoTrackOptions(position = CameraPosition.FRONT, captureParams = VideoCaptureParameter(640, 480, 24)),
            videoTrackPublishDefaults = VideoTrackPublishDefaults(videoEncoding = VideoEncoding(500_000, 24), simulcast = false, videoCodec = codec),
        ))
        room = r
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
                monitor = scope.launch { watchHealth(app, r, choice, sl, ss, first) }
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
        monitor?.cancel(); monitor = null; health = "{}"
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

    private fun num(v: Any?) = (v as? Number)?.toDouble()

    /**
     * Every 4 seconds: reads how the stream is doing (WebRTC's own numbers and
     * Android's heat level), lets StreamPlan pick the right settings, and
     * applies them without stopping the stream.
     */
    private suspend fun watchHealth(app: Context, r: Room, choice: StreamPlan.Choice, sl: Int, ss: Int, first: StreamPlan.Plan) {
        var applied = first
        (r.localParticipant.getTrackPublication(Track.Source.SCREEN_SHARE)?.track as? LocalVideoTrack)?.let { capSourceFps(it, first) }
        var calmSince = System.currentTimeMillis()
        var changedAt = System.currentTimeMillis()
        var lastHeat = thermal(app)
        var softwareSeen = false
        var tick = 0
        while (kotlin.coroutines.coroutineContext.isActive && room === r) {
            delay(4000)
            val track = r.localParticipant.getTrackPublication(Track.Source.SCREEN_SHARE)?.track as? LocalVideoTrack ?: continue
            val report = try { track.getRTCStats() } catch (_: Throwable) { null }
            var encoder = ""; var fps = 0.0; var limit = "none"; var uplink = 0.0; var rtt = 0.0; var sentW = 0; var sentH = 0
            report?.statsMap?.values?.forEach { st ->
                val m = st.members
                when (st.type) {
                    "outbound-rtp" -> if (m["kind"] == "video") {
                        (m["encoderImplementation"] as? String)?.let { encoder = it }
                        num(m["framesPerSecond"])?.let { fps = it }
                        (m["qualityLimitationReason"] as? String)?.let { limit = it }
                        num(m["frameWidth"])?.let { sentW = it.toInt() }
                        num(m["frameHeight"])?.let { sentH = it.toInt() }
                    }
                    "candidate-pair" -> if (m["state"] == "succeeded" && m["nominated"] == true) {
                        num(m["availableOutgoingBitrate"])?.let { uplink = maxOf(uplink, it) }
                        num(m["currentRoundTripTime"])?.let { rtt = it }
                    }
                }
            }
            // WebRTC fell back to the main processor even though the chip was expected.
            if (encoder.isNotEmpty() && listOf("libvpx", "libaom", "OpenH264", "c2.android", "OMX.google").any { encoder.contains(it, true) }) softwareSeen = true
            val heat = thermal(app)
            val now = System.currentTimeMillis()
            // Give the encoder a few seconds to settle after a change before judging it.
            val settled = now - changedAt > 8000
            val trouble = heat > lastHeat || (settled && (limit == "cpu" || limit == "bandwidth"))
            if (trouble) calmSince = now
            lastHeat = heat
            val p = StreamPlan.plan(StreamPlan.Input(sl, ss, choice.codec, choice.hardware && !softwareSeen, heat,
                (uplink / 1000).toInt(), if (settled) limit else "none", camOn, applied.tier, ((now - calmSince) / 1000).toInt()))
            if (p != applied) {
                applyPlan(app, track, p)
                changedAt = now
                applied = p
            }
            val level = when {
                heat >= StreamPlan.THERMAL_SEVERE -> "hot"
                limit == "bandwidth" || (uplink in 1.0..900_000.0) -> "network"
                limit == "cpu" || !(choice.hardware && !softwareSeen) -> "phone"
                else -> "good"
            }
            health = JSONObject().put("level", level).put("encoder", encoder).put("hardware", choice.hardware && !softwareSeen)
                .put("codec", choice.codec.name).put("fps", fps.toInt()).put("width", sentW).put("height", sentH)
                .put("planWidth", p.width).put("planHeight", p.height).put("planFps", p.fps).put("kbps", p.kbps)
                .put("uplinkKbps", (uplink / 1000).toInt()).put("rttMs", (rtt * 1000).toInt()).put("thermal", heat)
                .put("limit", limit).put("tier", p.tier).put("camera", camOn).toString()
            if (tick++ % 8 == 0) reportHealth()
        }
    }

    /**
     * Changes size / frame rate / data rate while live. The new size is also
     * stored in the track's options, which LiveKit uses when the phone turns
     * (portrait CrestArena, landscape game), so a turn keeps the new size.
     */
    private fun applyPlan(app: Context, track: LocalVideoTrack, p: StreamPlan.Plan) {
        try {
            track.options = track.options.copy(captureParams = VideoCaptureParameter(p.width, p.height, p.fps))
            if (isPortrait(app)) track.capturer.changeCaptureFormat(p.height, p.width, p.fps)
            else track.capturer.changeCaptureFormat(p.width, p.height, p.fps)
        } catch (_: Throwable) {}
        capSourceFps(track, p)
        try {
            // LiveKit keeps the sender internal; it is a plain WebRTC RtpSender.
            val sender = track.javaClass.methods.firstOrNull { it.name.startsWith("getSender") && it.parameterTypes.isEmpty() }?.invoke(track) as? RtpSender ?: return
            val params = sender.parameters
            for (e in params.encodings) { e.maxBitrateBps = p.kbps * 1000; e.maxFramerate = p.fps }
            sender.setParameters(params)
        } catch (_: Throwable) {}
    }

    /**
     * Drops extra frames where they come in. A 90/120 Hz screen hands over up
     * to 120 pictures a second; only the planned 15-30 are worth passing on.
     */
    private fun capSourceFps(track: LocalVideoTrack, p: StreamPlan.Plan) {
        try {
            var cls: Class<*>? = track.javaClass
            while (cls != null) {
                val f = cls.declaredFields.firstOrNull { VideoSource::class.java.isAssignableFrom(it.type) }
                if (f != null) {
                    f.isAccessible = true
                    (f.get(track) as? VideoSource)?.adaptOutputFormat(p.width, p.height, p.height, p.width, p.fps)
                    return
                }
                cls = cls.superclass
            }
        } catch (_: Throwable) {}
    }

    /** Sends the health numbers to the server log, so problems can be traced. */
    private fun reportHealth() {
        val id = streamId ?: return; val key = appKey ?: return; val h = health
        Thread {
            try {
                val conn = URL("${BuildConfig.SITE}/api/streams/$id/health").openConnection() as HttpURLConnection
                conn.requestMethod = "POST"; conn.connectTimeout = 10000; conn.readTimeout = 10000; conn.doOutput = true
                conn.setRequestProperty("Content-Type", "application/json")
                val body = JSONObject().put("key", key).put("health", JSONObject(h)).put("model", Build.MANUFACTURER + " " + Build.MODEL).put("android", Build.VERSION.SDK_INT)
                conn.outputStream.use { it.write(body.toString().toByteArray()) }
                conn.responseCode
            } catch (_: Exception) {}
        }.start()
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
