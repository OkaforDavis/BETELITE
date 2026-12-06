package com.crestarena.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContentResolver
import android.content.Context
import android.content.Intent
import android.media.AudioAttributes
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import org.json.JSONObject

/**
 * Builds CrestArena notifications with our own sounds:
 *  - alerts: match alerts, results, payouts ("gling-zzz", strong buzz)
 *  - chat:   every message, grouped per chat ("gling")
 *  - admin:  admin alerts, the loudest: alarm sound that repeats until opened
 */
object Notifier {
    const val CH_ALERTS = "alerts_v1"
    const val CH_CHAT = "chat_v1"
    const val CH_ADMIN = "admin_v1"
    const val CH_CONN = "conn_v1"

    private val BUZZ_ALERT = longArrayOf(0, 500, 150, 500, 150, 800)
    private val BUZZ_CHAT = longArrayOf(0, 250, 120, 250)
    private val BUZZ_ADMIN = longArrayOf(0, 900, 200, 900, 200, 900, 200, 1400)

    private fun sound(c: Context, name: String): Uri {
        val id = c.resources.getIdentifier(name, "raw", c.packageName)
        return Uri.parse("${ContentResolver.SCHEME_ANDROID_RESOURCE}://${c.packageName}/$id")
    }

    fun createChannels(c: Context) {
        if (Build.VERSION.SDK_INT < 26) return
        val nm = c.getSystemService(NotificationManager::class.java)
        val attrs = AudioAttributes.Builder()
            .setUsage(AudioAttributes.USAGE_NOTIFICATION_EVENT)
            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build()
        fun ch(id: String, name: String, desc: String, snd: String, buzz: LongArray) =
            NotificationChannel(id, name, NotificationManager.IMPORTANCE_HIGH).apply {
                description = desc
                setSound(sound(c, snd), attrs)
                enableVibration(true)
                vibrationPattern = buzz
                enableLights(true)
                lightColor = 0xFF19E68C.toInt()
                lockscreenVisibility = Notification.VISIBILITY_PUBLIC
                setShowBadge(true)
            }
        nm.createNotificationChannel(ch(CH_ALERTS, "Match alerts", "Your move, results, payouts and cups", "gling", BUZZ_ALERT))
        nm.createNotificationChannel(ch(CH_CHAT, "Messages", "Cup chat, match chat and private messages", "gling_short", BUZZ_CHAT))
        nm.createNotificationChannel(ch(CH_ADMIN, "Admin alerts", "For CrestArena admins: disputes, reviews, watched players", "admin_alarm", BUZZ_ADMIN))
        nm.createNotificationChannel(NotificationChannel(CH_CONN, "Connection", NotificationManager.IMPORTANCE_MIN).apply {
            description = "Shown while CrestArena keeps its alert connection open"
            setShowBadge(false)
        })
    }

    /** Shows a notification from a server payload (title, body, url, tag, kind, level, line). */
    fun show(c: Context, data: Map<String, String>) {
        val title = data["title"] ?: "CrestArena"
        val body = data["body"] ?: ""
        val url = data["url"] ?: "/"
        val kind = data["kind"] ?: ""
        val level = data["level"] ?: ""
        val tag = data["tag"]?.takeIf { it.isNotEmpty() } ?: "n_${System.currentTimeMillis()}"

        // Don't ring for a chat the player is looking at right now.
        if (kind == "chat" && MainActivity.visiblePath == Uri.parse(url).path) return

        val admin = level == "admin"
        val channel = when {
            admin -> CH_ADMIN
            kind == "chat" -> CH_CHAT
            else -> CH_ALERTS
        }
        val open = Intent(c, MainActivity::class.java).apply {
            action = Intent.ACTION_VIEW
            putExtra("url", url)
            putExtra("tag", tag)
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val pi = PendingIntent.getActivity(c, tag.hashCode(), open,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)

        val b = NotificationCompat.Builder(c, channel)
            .setSmallIcon(R.drawable.ic_stat)
            .setColor(0xFF19E68C.toInt())
            .setContentTitle(title)
            .setContentText(body)
            .setContentIntent(pi)
            .setAutoCancel(true)
            .setOnlyAlertOnce(false)
            .setPriority(if (admin) NotificationCompat.PRIORITY_MAX else NotificationCompat.PRIORITY_HIGH)
            .setCategory(if (kind == "chat") NotificationCompat.CATEGORY_MESSAGE else NotificationCompat.CATEGORY_EVENT)
            .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
            .setDefaults(0)

        if (Build.VERSION.SDK_INT < 26) {
            // Old phones have no channels: set sound and buzz here.
            b.setSound(sound(c, if (admin) "admin_alarm" else if (kind == "chat") "gling_short" else "gling"))
            b.setVibrate(if (admin) BUZZ_ADMIN else if (kind == "chat") BUZZ_CHAT else BUZZ_ALERT)
        }

        // Group every message of one chat into one notification that keeps ringing.
        val line = data["line"]
        if (kind == "chat" && !line.isNullOrEmpty()) {
            val lines = (Prefs.lines(c, tag) + line).takeLast(7)
            Prefs.setLines(c, tag, lines)
            if (lines.size > 1) {
                val style = NotificationCompat.InboxStyle().setBigContentTitle(title)
                lines.forEach { style.addLine(it) }
                b.setStyle(style)
                    .setContentText("${lines.size} new messages")
                    .setNumber(lines.size)
            } else {
                b.setStyle(NotificationCompat.BigTextStyle().bigText(body))
            }
        } else {
            b.setStyle(NotificationCompat.BigTextStyle().bigText(body))
        }

        val n = b.build()
        if (admin) n.flags = n.flags or Notification.FLAG_INSISTENT // repeat the alarm until opened
        try {
            NotificationManagerCompat.from(c).notify(tag, 1, n)
        } catch (e: SecurityException) {
            // Notifications not allowed yet.
        }
    }

    fun clear(c: Context, tag: String) {
        Prefs.clearLines(c, tag)
        NotificationManagerCompat.from(c).cancel(tag, 1)
    }

    fun fromJson(json: String): Map<String, String> {
        val o = JSONObject(json)
        val m = HashMap<String, String>()
        o.keys().forEach { k -> m[k] = o.opt(k)?.toString() ?: "" }
        return m
    }
}
