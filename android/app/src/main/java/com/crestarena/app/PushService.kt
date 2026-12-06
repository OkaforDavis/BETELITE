package com.crestarena.app

import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage

/** Receives Google's (free) Firebase Cloud Messaging deliveries, even when the app is closed. */
class PushService : FirebaseMessagingService() {
    override fun onMessageReceived(msg: RemoteMessage) {
        if (msg.data.isNotEmpty()) Notifier.show(this, msg.data)
    }

    override fun onNewToken(token: String) {
        // The website registers the new token next time it opens (it asks the app for it).
        Prefs.setFcmToken(this, token)
    }
}
