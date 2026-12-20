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

    fun bridge(context: Context): Bridge {
        // The Go part looks for the language where Linux keeps it, which
        // Android does not set: give it the one Android chose for the
        // application, which can change while it runs.
        Mobile.setLanguage(context.resources.configuration.locales.get(0).language)
        return bridge ?: synchronized(this) {
            bridge ?: run {
                val app = context.applicationContext
                Bridge(app.filesDir.absolutePath, KeystoreSecrets(app)).also { bridge = it }
            }
        }
    }
}
