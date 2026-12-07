package com.crestarena.app

import android.app.Application
import android.content.Context
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailabilityLight
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions

class CrestApp : Application() {
    override fun onCreate() {
        super.onCreate()
        Notifier.createChannels(this)
        Push.initFirebase(this)
        if (Prefs.socketKey(this) != null && Push.mode(this) == "socket") BackupService.start(this)
    }
}

/** Small key-value store for the app's own settings. */
object Prefs {
    private fun sp(c: Context) = c.getSharedPreferences("crest", Context.MODE_PRIVATE)
    fun socketKey(c: Context): String? = sp(c).getString("socketKey", null)
    fun setSocketKey(c: Context, k: String?) = sp(c).edit().putString("socketKey", k).apply()
    fun deviceKey(c: Context): String? = sp(c).getString("deviceKey", null)
    fun setDeviceKey(c: Context, k: String?) = sp(c).edit().putString("deviceKey", k).apply()
    fun lastUrl(c: Context): String? = sp(c).getString("lastUrl", null)?.takeIf { System.currentTimeMillis() - sp(c).getLong("lastAt", 0) < 6 * 3600_000L }
    fun setLastUrl(c: Context, u: String) = sp(c).edit().putString("lastUrl", u).putLong("lastAt", System.currentTimeMillis()).apply()
    fun fcmToken(c: Context): String? = sp(c).getString("fcmToken", null)
    fun setFcmToken(c: Context, t: String?) = sp(c).edit().putString("fcmToken", t).apply()
    fun lines(c: Context, tag: String): List<String> =
        sp(c).getString("lines:$tag", "")!!.split('\u0001').filter { it.isNotEmpty() }
    fun setLines(c: Context, tag: String, l: List<String>) =
        sp(c).edit().putString("lines:$tag", l.joinToString("\u0001")).apply()
    fun clearLines(c: Context, tag: String) = sp(c).edit().remove("lines:$tag").apply()
}

/** How this phone gets notifications: Google's delivery ("fcm") or our backup connection ("socket"). */
object Push {
    var firebaseReady = false
        private set

    fun hasGoogle(c: Context): Boolean = try {
        GoogleApiAvailabilityLight.getInstance().isGooglePlayServicesAvailable(c) == ConnectionResult.SUCCESS
    } catch (e: Throwable) { false }

    fun initFirebase(c: Context) {
        if (BuildConfig.FB_APP_ID.isEmpty() || !hasGoogle(c)) return
        try {
            if (FirebaseApp.getApps(c).isEmpty()) {
                FirebaseApp.initializeApp(c, FirebaseOptions.Builder()
                    .setApplicationId(BuildConfig.FB_APP_ID)
                    .setApiKey(BuildConfig.FB_API_KEY)
                    .setProjectId(BuildConfig.FB_PROJECT_ID)
                    .setGcmSenderId(BuildConfig.FB_SENDER_ID)
                    .build())
            }
            firebaseReady = true
        } catch (e: Throwable) {
            firebaseReady = false
        }
    }

    fun mode(c: Context): String = if (firebaseReady && hasGoogle(c)) "fcm" else "socket"
}
