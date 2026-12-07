package com.crestarena.app

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.RemoteInput
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL

/** Handles notification buttons: Reply (chats) and "I'm ready" (matches), without opening the app. */
class ActionReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, intent: Intent) {
        val action = intent.getStringExtra("action") ?: return
        val url = intent.getStringExtra("url") ?: return
        val tag = intent.getStringExtra("tag") ?: return
        val title = intent.getStringExtra("title") ?: "CrestArena"
        val text = RemoteInput.getResultsFromIntent(intent)?.getCharSequence(Notifier.REPLY_KEY)?.toString()?.trim() ?: ""
        val key = Prefs.deviceKey(c)
        if (action == "reply" && text.isEmpty()) return
        val pending = goAsync()
        Thread {
            var err: String? = null
            try {
                if (key == null) throw Exception("Open CrestArena and sign in again.")
                val conn = URL(BuildConfig.SITE + "/api/device/act").openConnection() as HttpURLConnection
                conn.requestMethod = "POST"
                conn.connectTimeout = 10000; conn.readTimeout = 10000
                conn.doOutput = true
                conn.setRequestProperty("Content-Type", "application/json")
                conn.outputStream.use { it.write(JSONObject().put("key", key).put("action", action).put("url", url).put("text", text).toString().toByteArray()) }
                if (conn.responseCode !in 200..299) {
                    val body = (conn.errorStream ?: conn.inputStream).bufferedReader().readText()
                    err = try { JSONObject(body).optString("error").ifEmpty { JSONObject(body).optString("message") } } catch (_: Exception) { "" }
                    if (err.isNullOrEmpty()) err = "Couldn't send. Tap to open CrestArena."
                }
            } catch (e: Exception) {
                err = e.message ?: "No connection. Tap to open CrestArena."
            }
            Notifier.showSent(c, tag, title, url, if (action == "reply") "You: $text" else "You told your opponent you're ready ✓", err)
            pending.finish()
        }.start()
    }
}
