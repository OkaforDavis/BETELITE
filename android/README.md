# CrestArena Android app

A small native app that shows crestarena.com and adds what a web app can't:
notifications with our own sounds that arrive when the app is closed, the
loudest admin alerts, Google sign-in, and battery settings. It's downloaded
from crestarena.com (`/download/android`), **not** Google Play, so Google
takes nothing from payments (they stay on Paystack/Flutterwave).

## How notifications reach the phone
- **Phones with Google services:** Firebase Cloud Messaging (free delivery
  only; no Play Store involved). The server sends with the same Firebase
  project and service account it already uses for sign-in.
- **Phones without Google services:** the app keeps its own connection open to
  `wss://crestarena.com/ws/device` and shows a small "alerts are on" notice.

## One-time setup (Firebase console)
1. Project settings → Your apps → Add app → Android.
   Package name `com.crestarena.app`, SHA-1 of the signing key (in
   `C:\Users\okafo\CrestArena-Keys`, see README there).
2. Download `google-services.json` into `android/app/` (public IDs, safe to commit).
3. Authentication → Sign-in method → Google must be enabled (it already is).

## Build and publish
Requires JDK 17 + Android SDK (installed in `C:\Users\okafo\tools`).
```
export JAVA_HOME="C:/Users/okafo/tools/jdk-17.0.21.1+2"
./gradlew assembleRelease
python publish.py "What's new"
```
Bump `versionCode` and `versionName` in `app/build.gradle.kts` for every
release; installed apps see the update prompt from `download/android.json`.

The signing key is NOT in this repo. If it's lost, installed apps can't be
updated. Keep `C:\Users\okafo\CrestArena-Keys` backed up.
