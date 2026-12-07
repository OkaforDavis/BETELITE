package com.crestarena.app

import android.content.Context
import android.net.Uri
import android.os.Bundle

/** Unread number on the launcher icon. Honor/Huawei have their own badge API; other launchers use notification dots. */
object Badge {
    fun set(c: Context, n: Int) {
        val extras = Bundle().apply {
            putString("package", c.packageName)
            putString("class", MainActivity::class.java.name)
            putInt("badgenumber", n.coerceIn(0, 99))
        }
        for (auth in listOf("com.hihonor.android.launcher.settings", "com.huawei.android.launcher.settings")) {
            try { c.contentResolver.call(Uri.parse("content://$auth/badge/"), "change_badge", null, extras) } catch (_: Throwable) {}
        }
    }
}
