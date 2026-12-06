# The website calls these through window.CrestNative.
-keepclassmembers class com.crestarena.app.NativeBridge {
    @android.webkit.JavascriptInterface <methods>;
}
-keep class com.google.android.libraries.identity.googleid.** { *; }
-dontwarn okhttp3.internal.platform.**
-dontwarn org.conscrypt.**
-dontwarn org.bouncycastle.**
-dontwarn org.openjsse.**
