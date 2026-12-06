package com.crestarena.app

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/** Restarts the backup connection after the phone restarts or the app updates. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, intent: Intent) {
        if (Prefs.socketKey(c) != null && Push.mode(c) == "socket") BackupService.start(c)
    }
}
