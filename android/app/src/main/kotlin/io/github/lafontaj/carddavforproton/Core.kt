package io.github.lafontaj.carddavforproton

import android.content.Context
import io.github.lafontaj.mobile.Bridge
import io.github.lafontaj.mobile.Mobile

/**
 * The Go part, one per process: the screen and the synchronisation share
 * it, so that they never write the settings file at the same time.
 */
object Core {
    @Volatile private var bridge: Bridge? = null

    fun bridge(context: Context): Bridge =
        bridge ?: synchronized(this) {
            bridge ?: run {
                val app = context.applicationContext
                Mobile.setLanguage("auto")
                Bridge(app.filesDir.absolutePath, KeystoreSecrets(app)).also { bridge = it }
            }
        }
}
