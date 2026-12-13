package com.crestarena.app

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.media.RingtoneManager
import android.net.Uri
import android.os.Build
import android.os.CancellationSignal
import android.os.PowerManager
import android.provider.Settings
import android.webkit.JavascriptInterface
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.credentials.ClearCredentialStateRequest
import androidx.credentials.CredentialManager
import androidx.credentials.CredentialManagerCallback
import androidx.credentials.GetCredentialRequest
import androidx.credentials.GetCredentialResponse
import androidx.credentials.exceptions.ClearCredentialException
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import com.google.android.libraries.identity.googleid.GetSignInWithGoogleOption
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential
import com.google.firebase.messaging.FirebaseMessaging
import org.json.JSONObject
import java.util.concurrent.Executors

/**
 * window.CrestNative: what the website can ask the app to do. Calls that take
 * an id answer later through window.__crestNative.resolve(id, ok, value).
 */
class NativeBridge(private val a: MainActivity) {
    private val ui = ContextCompat.getMainExecutor(a)

    private fun resolve(id: String, ok: Boolean, valueJson: String) = ui.execute {
        a.web.evaluateJavascript("window.__crestNative&&window.__crestNative.resolve(${JSONObject.quote(id)},$ok,$valueJson)", null)
    }

    private fun batteryOk(): Boolean {
        val pm = a.getSystemService(PowerManager::class.java)
        return Build.VERSION.SDK_INT < 23 || pm.isIgnoringBatteryOptimizations(a.packageName)
    }

    @JavascriptInterface
    fun info(): String = JSONObject().apply {
        put("app", "android")
        put("version", BuildConfig.VERSION_NAME)
        put("versionCode", BuildConfig.VERSION_CODE)
        put("push", Push.mode(a))
        put("notifications", NotificationManagerCompat.from(a).areNotificationsEnabled())
        put("battery", batteryOk())
        put("google", Push.hasGoogle(a) && BuildConfig.GOOGLE_WEB_CLIENT_ID.isNotEmpty())
        put("token", Prefs.fcmToken(a) ?: "")
        put("deviceKey", Prefs.deviceKey(a) ?: "")
        put("brand", Build.MANUFACTURER)
        put("screenStream", Build.VERSION.SDK_INT >= 23) // can stream the screen (Go live → Screen)
        put("streamHealth", true) // app 1.4.2+: LiveStream health numbers
        put("faceCam", true) // Screen + face camera (app 1.3+)
        put("live", LiveStream.streamId ?: "")
    }.toString()

    /** Answers {kind:"fcm", token} or {kind:"socket"}. */
    @JavascriptInterface
    fun pushToken(id: String) {
        if (Push.mode(a) != "fcm") {
            resolve(id, true, """{"kind":"socket"}"""); return
        }
        try {
            FirebaseMessaging.getInstance().token.addOnCompleteListener { t ->
                if (t.isSuccessful && !t.result.isNullOrEmpty()) {
                    Prefs.setFcmToken(a, t.result)
                    resolve(id, true, JSONObject().put("kind", "fcm").put("token", t.result).toString())
                } else resolve(id, true, """{"kind":"socket"}""")
            }
        } catch (e: Exception) {
            resolve(id, true, """{"kind":"socket"}""")
        }
    }

    /** Private key the app uses for notification buttons (reply, I'm ready). */
    @JavascriptInterface
    fun setDeviceKey(key: String) = Prefs.setDeviceKey(a, key.ifEmpty { null })

    /** Small buzz on important taps. */
    @JavascriptInterface
    fun haptic() = ui.execute { a.web.performHapticFeedback(android.view.HapticFeedbackConstants.VIRTUAL_KEY) }

    /** Number on the app icon (Honor/Huawei launchers; others show notification dots). */
    /** Full-screen video: true turns the phone to landscape, false lets it turn freely again. */
    @JavascriptInterface
    fun setLandscape(on: Boolean) = ui.execute { a.landscape(on) }

    @JavascriptInterface
    fun setBadge(n: Int) = Badge.set(a, n)

    @JavascriptInterface
    fun setSocketKey(key: String) {
        Prefs.setSocketKey(a, key)
        ui.execute { BackupService.start(a) }
    }

    @JavascriptInterface
    fun requestNotifications(id: String) = ui.execute {
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(a, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            a.askNotifications { granted -> resolve(id, true, granted.toString()) }
        } else {
            val on = NotificationManagerCompat.from(a).areNotificationsEnabled()
            if (!on) openNotificationSettings()
            resolve(id, true, on.toString())
        }
    }

    @JavascriptInterface
    fun openNotificationSettings() = ui.execute {
        val i = if (Build.VERSION.SDK_INT >= 26) Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, a.packageName)
        else Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + a.packageName))
        a.startSafely(i)
    }

    /** Asks Android to stop putting CrestArena to sleep (battery optimisation). */
    @JavascriptInterface
    fun requestBattery() = ui.execute {
        if (Build.VERSION.SDK_INT < 23) return@execute
        if (!batteryOk()) {
            @Suppress("BatteryLife")
            val ok = a.startSafely(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + a.packageName)))
            if (ok) return@execute
        }
        a.startSafely(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
    }

    @JavascriptInterface
    fun openAppSettings() = ui.execute {
        a.startSafely(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + a.packageName)))
    }

    @JavascriptInterface
    fun playSound(name: String) = ui.execute {
        val id = a.resources.getIdentifier(name.ifEmpty { "gling" }, "raw", a.packageName)
        if (id != 0) RingtoneManager.getRingtone(a, Uri.parse("android.resource://${a.packageName}/$id"))?.play()
    }

    @JavascriptInterface
    fun share(text: String, url: String) = ui.execute {
        val i = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, if (url.isEmpty()) text else "$text $url")
        a.startSafely(Intent.createChooser(i, "Share"))
    }

    /** Google sign-in done by Android (Google blocks it inside web views); answers the ID token. */
    @JavascriptInterface
    fun googleSignIn(id: String) = ui.execute {
        if (BuildConfig.GOOGLE_WEB_CLIENT_ID.isEmpty()) { resolve(id, false, JSONObject.quote("Google sign-in isn't available in this version. Use email and password.")); return@execute }
        val req = GetCredentialRequest.Builder()
            .addCredentialOption(GetSignInWithGoogleOption.Builder(BuildConfig.GOOGLE_WEB_CLIENT_ID).build())
            .build()
        CredentialManager.create(a).getCredentialAsync(a, req, CancellationSignal(), Executors.newSingleThreadExecutor(),
            object : CredentialManagerCallback<GetCredentialResponse, GetCredentialException> {
                override fun onResult(result: GetCredentialResponse) {
                    try {
                        val tok = GoogleIdTokenCredential.createFrom(result.credential.data).idToken
                        resolve(id, true, JSONObject.quote(tok))
                    } catch (e: Exception) {
                        resolve(id, false, JSONObject.quote("Couldn't read your Google account. Try again."))
                    }
                }
                override fun onError(e: GetCredentialException) {
                    val msg = if (e is GetCredentialCancellationException) "cancelled" else (e.message ?: "Google sign-in failed")
                    resolve(id, false, JSONObject.quote(msg))
                }
            })
    }

    /**
     * Go live → Screen: asks for the microphone, then Android's screen-capture
     * prompt, then streams. Answers true when live.
     */
    @JavascriptInterface
    fun startScreenStream(id: String, url: String, token: String, streamId: String, appKey: String, title: String) =
        startScreenStream(id, url, token, streamId, appKey, title, false)

    /** camera = also show the player's face in a bubble. Answers {"camera": true/false}. */
    @JavascriptInterface
    fun startScreenStream(id: String, url: String, token: String, streamId: String, appKey: String, title: String, camera: Boolean) = ui.execute {
        if (LiveStream.isLive && LiveStream.streamId == streamId) { resolve(id, true, """{"camera":$camera}"""); return@execute }
        val perms = if (camera) arrayOf(Manifest.permission.RECORD_AUDIO, Manifest.permission.CAMERA) else arrayOf(Manifest.permission.RECORD_AUDIO)
        a.askPermissions(perms) { got ->
            if (got[Manifest.permission.RECORD_AUDIO] != true) {
                resolve(id, false, JSONObject.quote("Allow the microphone so viewers can hear you and your game. Open app settings → Permissions → Microphone."))
                return@askPermissions
            }
            a.askScreen { data ->
                if (data == null) { resolve(id, false, JSONObject.quote("cancelled")); return@askScreen }
                val cam = camera && got[Manifest.permission.CAMERA] == true
                LiveStream.start(a, url, token, data, streamId, appKey, title, cam) { err ->
                    if (err == null) resolve(id, true, """{"camera":$cam}""") else resolve(id, false, JSONObject.quote(err))
                }
            }
        }
    }

    /** Do Not Disturb settings, so other apps' message pop-ups don't show on stream. */
    @JavascriptInterface
    fun openDnd() = ui.execute {
        if (!a.startSafely(Intent("android.settings.ZEN_MODE_SETTINGS"))) a.startSafely(Intent(Settings.ACTION_SOUND_SETTINGS))
    }

    @JavascriptInterface
    fun setStreamCamera(on: Boolean) = ui.execute { LiveStream.setCamera(a, on) }

    /** How the live screen stream is doing (see LiveStream.watchHealth); "{}" when not live. */
    @JavascriptInterface
    fun streamHealth(): String = LiveStream.health

    @JavascriptInterface
    fun stopScreenStream() = ui.execute { LiveStream.stop(a, notifyServer = true) }

    @JavascriptInterface
    fun signOut() {
        ui.execute { LiveStream.stop(a, notifyServer = true) }
        Prefs.setSocketKey(a, null)
        Prefs.setDeviceKey(a, null)
        Badge.set(a, 0)
        ui.execute { BackupService.stop(a) }
        if (Push.firebaseReady) try { FirebaseMessaging.getInstance().deleteToken() } catch (_: Exception) {}
        Prefs.setFcmToken(a, null)
        CredentialManager.create(a).clearCredentialStateAsync(ClearCredentialStateRequest(), CancellationSignal(), Executors.newSingleThreadExecutor(),
            object : CredentialManagerCallback<Void?, ClearCredentialException> {
                override fun onResult(result: Void?) {}
                override fun onError(e: ClearCredentialException) {}
            })
    }
}
