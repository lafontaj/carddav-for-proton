package io.github.lafontaj.carddavforproton

import android.content.Context
import android.content.SharedPreferences

/** The outcome of the last synchronisation of one account, for the screen. */
class SyncStatus(context: Context, private val account: String) {
    private val prefs: SharedPreferences = prefs(context)

    val running get() = prefs.getBoolean("$account.running", false)
    val time get() = prefs.getLong("$account.time", 0L)
    val contacts get() = prefs.getInt("$account.contacts", 0)
    val added get() = prefs.getInt("$account.added", 0)
    val changed get() = prefs.getInt("$account.changed", 0)
    val removed get() = prefs.getInt("$account.removed", 0)
    /** "" after a success, else "network", "session" or "other". */
    val failure get() = prefs.getString("$account.failure", "") ?: ""
    val detail get() = prefs.getString("$account.detail", "") ?: ""

    fun started() = prefs.edit().putBoolean("$account.running", true).apply()

    fun succeeded(contacts: Int, added: Int, changed: Int, removed: Int) = prefs.edit()
        .putBoolean("$account.running", false)
        .putLong("$account.time", System.currentTimeMillis())
        .putInt("$account.contacts", contacts)
        .putInt("$account.added", added)
        .putInt("$account.changed", changed)
        .putInt("$account.removed", removed)
        .putString("$account.failure", "")
        .putString("$account.detail", "")
        .apply()

    fun failed(kind: String, detail: String?) = prefs.edit()
        .putBoolean("$account.running", false)
        .putLong("$account.time", System.currentTimeMillis())
        .putString("$account.failure", kind.ifEmpty { "other" })
        .putString("$account.detail", detail ?: "")
        .apply()

    fun forget() {
        val edit = prefs.edit()
        prefs.all.keys.filter { it.startsWith("$account.") }.forEach { edit.remove(it) }
        edit.apply()
    }

    companion object {
        fun prefs(context: Context): SharedPreferences =
            context.getSharedPreferences("status", Context.MODE_PRIVATE)
    }
}
