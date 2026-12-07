import groovy.json.JsonSlurper
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

// Firebase settings come from app/google-services.json (download it from the
// Firebase console after adding the Android app). It holds public IDs, not
// secrets. Without it the app still works and uses the backup connection for
// notifications, and Google sign-in is hidden.
data class Fb(val appId: String, val apiKey: String, val projectId: String, val senderId: String, val webClientId: String)
fun readFirebase(): Fb {
    val f = file("google-services.json")
    if (!f.exists()) return Fb("", "", "", "", "")
    @Suppress("UNCHECKED_CAST")
    val j = JsonSlurper().parse(f) as Map<String, Any?>
    val info = j["project_info"] as Map<String, Any?>
    val clients = j["client"] as List<Map<String, Any?>>
    val c = clients.firstOrNull {
        ((it["client_info"] as Map<String, Any?>)["android_client_info"] as Map<String, Any?>)["package_name"] == "com.crestarena.app"
    } ?: clients.first()
    val appId = (c["client_info"] as Map<String, Any?>)["mobilesdk_app_id"] as String
    val apiKey = ((c["api_key"] as List<Map<String, Any?>>).first())["current_key"] as String
    val oauth = (c["oauth_client"] as? List<Map<String, Any?>>).orEmpty()
    val web = oauth.firstOrNull { (it["client_type"] as? Number)?.toInt() == 3 }?.get("client_id") as? String ?: ""
    return Fb(appId, apiKey, info["project_id"] as String, info["project_number"] as String, web)
}
val fb = readFirebase()

// Release signing key lives outside the repo (never commit it).
val signing = Properties().apply {
    val p = System.getenv("CREST_KEYSTORE_PROPS") ?: "C:/Users/okafo/CrestArena-Keys/keystore.properties"
    val f = file(p)
    if (f.exists()) f.inputStream().use { load(it) }
}

android {
    namespace = "com.crestarena.app"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.crestarena.app"
        minSdk = 24
        targetSdk = 35
        versionCode = 3
        versionName = "1.2.0"
        // Phone chips only (keeps the download small; covers all phones from the last ~10 years).
        ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a") }
        buildConfigField("String", "SITE", "\"https://crestarena.com\"")
        buildConfigField("String", "FB_APP_ID", "\"${fb.appId}\"")
        buildConfigField("String", "FB_API_KEY", "\"${fb.apiKey}\"")
        buildConfigField("String", "FB_PROJECT_ID", "\"${fb.projectId}\"")
        buildConfigField("String", "FB_SENDER_ID", "\"${fb.senderId}\"")
        buildConfigField("String", "GOOGLE_WEB_CLIENT_ID", "\"${fb.webClientId}\"")
    }

    signingConfigs {
        if (signing.getProperty("storeFile") != null) {
            create("release") {
                storeFile = file(signing.getProperty("storeFile"))
                storePassword = signing.getProperty("storePassword")
                keyAlias = signing.getProperty("keyAlias")
                keyPassword = signing.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.findByName("release")
        }
    }
    buildFeatures { buildConfig = true }
    // Compress the video engine inside the APK: about half the download on mobile data.
    packaging { jniLibs { useLegacyPackaging = true } }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
}

dependencies {
    implementation("androidx.core:core-ktx:1.13.1")
    implementation("com.google.firebase:firebase-messaging:24.1.0")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("androidx.credentials:credentials:1.3.0")
    implementation("androidx.credentials:credentials-play-services-auth:1.3.0")
    implementation("com.google.android.libraries.identity.googleid:googleid:1.1.1")
    // Screen streaming for Go live (same LiveKit service as the website).
    implementation("io.livekit:livekit-android:2.30.0")
}
