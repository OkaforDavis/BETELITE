package com.crestarena.app

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.view.View
import android.view.ViewGroup
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.media.projection.MediaProjectionManager
import android.webkit.CookieManager
import android.webkit.PermissionRequest
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import android.widget.ImageView
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import org.json.JSONObject
import java.lang.ref.WeakReference
import java.net.HttpURLConnection
import java.net.URL

/** The app: crestarena.com in a full-screen web view, plus native notifications. */
class MainActivity : Activity() {
    lateinit var web: WebView
    private lateinit var root: FrameLayout
    private var fileCallback: ValueCallback<Array<Uri>>? = null
    private var permCallback: ((Boolean) -> Unit)? = null
    private var fullView: View? = null
    private var fullCallback: WebChromeClient.CustomViewCallback? = null
    private var splash: View? = null
    private var permsCallback: ((Map<String, Boolean>) -> Unit)? = null
    private var screenCallback: ((Intent?) -> Unit)? = null

    companion object {
        /** Path of the page on screen (null when the app isn't visible): chats on screen don't ring. */
        @Volatile var visiblePath: String? = null
        /** The open app window, so background work (the live stream) can tell the website. */
        @Volatile var current: WeakReference<MainActivity>? = null
        private const val PERMS_REQ = 43
        private const val SCREEN_REQ = 44
        private const val FILE_REQ = 41
        private const val PERM_REQ = 42
        private val INSIDE = listOf("crestarena.com", "paystack.com", "paystack.co", "flutterwave.com", "ravepay.co", "firebaseapp.com")
    }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        current = WeakReference(this)
        root = FrameLayout(this)
        web = WebView(this)
        root.addView(web, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        // Logo on the dark background until the first page has drawn: no blank or white flash.
        splash = FrameLayout(this).apply {
            setBackgroundColor(0xFF0B111C.toInt())
            val px = (96 * resources.displayMetrics.density).toInt()
            addView(ImageView(context).apply { setImageResource(R.mipmap.ic_launcher) }, FrameLayout.LayoutParams(px, px, android.view.Gravity.CENTER))
        }
        root.addView(splash, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        root.postDelayed({ hideSplash() }, 6000) // never keep it longer than this
        setContentView(root)

        web.setBackgroundColor(0xFF0B111C.toInt())
        with(web.settings) {
            javaScriptEnabled = true
            domStorageEnabled = true
            databaseEnabled = true
            mediaPlaybackRequiresUserGesture = false
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            userAgentString = "$userAgentString CrestArenaApp/${BuildConfig.VERSION_NAME}"
            // Follow the phone's font size, but cap it so layouts don't break.
            textZoom = (resources.configuration.fontScale * 100).toInt().coerceIn(100, 115)
            cacheMode = WebSettings.LOAD_DEFAULT
        }
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, true)
        web.addJavascriptInterface(NativeBridge(this), "CrestNative")

        web.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, req: WebResourceRequest): Boolean {
                val u = req.url
                val host = u.host ?: ""
                if ((u.scheme == "https" || u.scheme == "http") && INSIDE.any { host == it || host.endsWith(".$it") }) return false
                startSafely(Intent(Intent.ACTION_VIEW, u)) // other sites, WhatsApp, phone, email: outside the app
                return true
            }
            override fun doUpdateVisitedHistory(view: WebView, url: String, isReload: Boolean) {
                visiblePath = Uri.parse(url).path
                if (url.startsWith(BuildConfig.SITE)) Prefs.setLastUrl(this@MainActivity, url)
            }
            override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) {}
            override fun onPageCommitVisible(view: WebView, url: String) { hideSplash() }
            override fun onPageFinished(view: WebView, url: String) { hideSplash() }
            override fun onReceivedError(view: WebView, req: WebResourceRequest, err: WebResourceError) {
                if (req.isForMainFrame) showOffline()
            }
        }
        web.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(view: WebView, cb: ValueCallback<Array<Uri>>, params: FileChooserParams): Boolean {
                fileCallback?.onReceiveValue(null)
                fileCallback = cb
                return try {
                    startActivityForResult(params.createIntent(), FILE_REQ); true
                } catch (e: ActivityNotFoundException) {
                    fileCallback = null; false
                }
            }
            // Camera and microphone for "Go live" with the camera (crestarena.com only).
            override fun onPermissionRequest(req: PermissionRequest) {
                val host = req.origin.host ?: ""
                if (host != "crestarena.com" && !host.endsWith(".crestarena.com")) { req.deny(); return }
                val need = req.resources.mapNotNull {
                    when (it) {
                        PermissionRequest.RESOURCE_VIDEO_CAPTURE -> Manifest.permission.CAMERA
                        PermissionRequest.RESOURCE_AUDIO_CAPTURE -> Manifest.permission.RECORD_AUDIO
                        else -> null
                    }
                }
                if (need.isEmpty()) { req.deny(); return }
                askPermissions(need.toTypedArray()) { got ->
                    val allowed = req.resources.filter {
                        (it == PermissionRequest.RESOURCE_VIDEO_CAPTURE && got[Manifest.permission.CAMERA] == true) ||
                            (it == PermissionRequest.RESOURCE_AUDIO_CAPTURE && got[Manifest.permission.RECORD_AUDIO] == true)
                    }
                    if (allowed.isEmpty()) req.deny() else req.grant(allowed.toTypedArray())
                }
            }
            override fun onShowCustomView(view: View, callback: CustomViewCallback) {
                fullView = view; fullCallback = callback
                root.addView(view, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
                web.visibility = View.GONE
                bars(false)
            }
            override fun onHideCustomView() {
                fullView?.let { root.removeView(it) }
                fullView = null
                web.visibility = View.VISIBLE
                landscape(false); bars(true)
                fullCallback?.onCustomViewHidden()
            }
        }

        if (savedInstanceState != null) web.restoreState(savedInstanceState)
        else web.loadUrl(urlFor(intent) ?: Prefs.lastUrl(this) ?: BuildConfig.SITE) // reopen where you were
        checkForUpdate()
    }

    private fun urlFor(i: Intent?): String? {
        i ?: return null
        i.getStringExtra("tag")?.let { Notifier.clear(this, it) }
        i.getStringExtra("url")?.let { p -> return BuildConfig.SITE + (if (p.startsWith("/")) p else "/$p") }
        val d = i.data ?: return null
        return if (d.host?.endsWith("crestarena.com") == true) d.toString() else null
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        urlFor(intent)?.let { web.loadUrl(it) }
    }

    override fun onResume() {
        super.onResume()
        visiblePath = web.url?.let { Uri.parse(it).path }
        web.onResume()
        web.resumeTimers()
        web.evaluateJavascript("document.dispatchEvent(new Event('crest-app-resume'))", null)
        if (Prefs.socketKey(this) != null && Push.mode(this) == "socket") BackupService.start(this)
    }

    override fun onDestroy() {
        if (current?.get() === this) current = null
        super.onDestroy()
    }

    override fun onPause() {
        visiblePath = null
        web.onPause()
        // While streaming, the game needs the processor: freeze the page's
        // timers and animations until CrestArena is opened again (the stream
        // itself, its notification and alerts run natively, not in the page).
        if (LiveStream.isLive) web.pauseTimers()
        super.onPause()
    }

    override fun onSaveInstanceState(out: Bundle) {
        super.onSaveInstanceState(out)
        web.saveState(out)
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        when {
            fullView != null -> web.webChromeClient?.onHideCustomView()
            web.canGoBack() -> web.goBack()
            else -> moveTaskToBack(true) // keep it running so alerts stay fast
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == FILE_REQ) {
            fileCallback?.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(resultCode, data))
            fileCallback = null
        } else if (requestCode == SCREEN_REQ) {
            screenCallback?.invoke(if (resultCode == RESULT_OK) data else null)
            screenCallback = null
        } else super.onActivityResult(requestCode, resultCode, data)
    }

    /** Asks for Android permissions the player hasn't given yet; answers which ones we have. */
    fun askPermissions(perms: Array<String>, cb: (Map<String, Boolean>) -> Unit) {
        val missing = perms.filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isEmpty() || Build.VERSION.SDK_INT < 23) { cb(perms.associateWith { true }); return }
        permsCallback = cb
        requestPermissions(missing.toTypedArray(), PERMS_REQ)
    }

    /** Android's "Start recording or casting?" prompt; answers the permission to capture, or null. */
    fun askScreen(cb: (Intent?) -> Unit) {
        screenCallback?.invoke(null)
        screenCallback = cb
        try {
            val mpm = getSystemService(MediaProjectionManager::class.java)
            // Entire screen only: Android 14's "single app" mode streams a blank picture on many phones with games.
            val i = if (Build.VERSION.SDK_INT >= 34) mpm.createScreenCaptureIntent(android.media.projection.MediaProjectionConfig.createConfigForDefaultDisplay())
            else mpm.createScreenCaptureIntent()
            startActivityForResult(i, SCREEN_REQ)
        } catch (e: Exception) {
            screenCallback = null; cb(null)
        }
    }

    fun askNotifications(cb: (Boolean) -> Unit) {
        if (Build.VERSION.SDK_INT < 33) { cb(true); return }
        permCallback = cb
        requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), PERM_REQ)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, results: IntArray) {
        if (requestCode == PERMS_REQ) {
            val cb = permsCallback; permsCallback = null
            cb?.invoke(permissions.associateWith { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED })
            return
        }
        if (requestCode == PERM_REQ) {
            val granted = results.isNotEmpty() && results[0] == android.content.pm.PackageManager.PERMISSION_GRANTED
            if (!granted && Build.VERSION.SDK_INT >= 33 && !shouldShowRequestPermissionRationale(Manifest.permission.POST_NOTIFICATIONS)) {
                // Blocked for good: the only way back is the settings page.
                startSafely(Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, packageName))
            }
            permCallback?.invoke(granted)
            permCallback = null
        }
    }

    private fun hideSplash() {
        val s = splash ?: return
        splash = null
        s.animate().alpha(0f).setDuration(220).withEndAction { root.removeView(s) }.start()
    }

    /** Full-screen video of a wide stream: turn the phone sideways (off: back to normal). */
    fun landscape(on: Boolean) {
        requestedOrientation = if (on) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
    }

    /** Status and navigation bars: hidden in full screen (a swipe shows them for a moment). */
    private fun bars(show: Boolean) {
        val c = WindowInsetsControllerCompat(window, window.decorView)
        if (show) c.show(WindowInsetsCompat.Type.systemBars())
        else {
            c.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            c.hide(WindowInsetsCompat.Type.systemBars())
        }
    }

    fun startSafely(i: Intent): Boolean = try {
        startActivity(i); true
    } catch (e: Exception) { false }

    private fun showOffline() {
        web.loadDataWithBaseURL(BuildConfig.SITE, """
            <html><body style="background:#0B111C;color:#E8EEF7;font-family:sans-serif;display:flex;align-items:center;justify-content:center;height:100vh;margin:0;text-align:center">
            <div style="padding:24px"><h2>You're offline</h2><p style="color:#8A97AB">Check your data or Wi-Fi, then try again.</p>
            <button onclick="location.href='${BuildConfig.SITE}'" style="background:#19E68C;border:0;border-radius:12px;padding:14px 28px;font-weight:700;font-size:16px">Try again</button></div>
            </body></html>""".trimIndent(), "text/html", "utf-8", null)
    }

    /** New versions are announced in /download/android.json; the file itself is on GitHub Releases. */
    private fun checkForUpdate() {
        Thread {
            try {
                val c = URL(BuildConfig.SITE + "/download/android.json").openConnection() as HttpURLConnection
                c.connectTimeout = 8000; c.readTimeout = 8000
                if (c.responseCode != 200) return@Thread
                val j = JSONObject(c.inputStream.bufferedReader().readText())
                if (j.optInt("versionCode") <= BuildConfig.VERSION_CODE) return@Thread
                runOnUiThread {
                    if (isFinishing) return@runOnUiThread
                    AlertDialog.Builder(this)
                        .setTitle("Update CrestArena")
                        .setMessage(j.optString("notes", "A new version of the app is ready.") + "\n\nIt downloads from CrestArena's official page on GitHub. Open the file when it finishes to install.")
                        .setPositiveButton("Download") { _, _ -> startSafely(Intent(Intent.ACTION_VIEW, Uri.parse(BuildConfig.SITE + "/download/android"))) }
                        .setNegativeButton("Later", null)
                        .show()
                }
            } catch (_: Exception) {}
        }.start()
    }
}
