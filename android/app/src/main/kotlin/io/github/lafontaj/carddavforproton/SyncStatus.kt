package io.github.lafontaj.carddavforproton

import android.content.Context
import android.content.SharedPreferences

/**
 * The outcome of the last synchronisation of one account, for the screen,
 * and the user's answer about deletions held back.
 */
class SyncStatus(context: Context, private val account: String) {
    private val prefs: SharedPreferences = prefs(context)

    val running get() = prefs.getBoolean("$account.running", false)
    val time get() = prefs.getLong("$account.time", 0L)
    val contacts get() = prefs.getInt("$account.contacts", 0)
    val added get() = prefs.getInt("$account.added", 0)
    val changed get() = prefs.getInt("$account.changed", 0)
    val removed get() = prefs.getInt("$account.removed", 0)
    /** Contacts created, changed or deleted at Proton from the phone. */
    val sent get() = prefs.getInt("$account.sent", 0)
    /** Contacts changed on both sides: the phone's version went to the trash. */
    val conflicts get() = prefs.getInt("$account.conflicts", 0)
    /** Deletions held back because there were too many at once. */
    val held get() = prefs.getInt("$account.held", 0)
    /** Contacts Proton refused, each with Proton's reason, one per line. */
    val refused get() = (prefs.getString("$account.refused", "") ?: "").lines().filter { it.isNotEmpty() }
    /** "" after a success, else "network", "session" or "other". */
    val failure get() = prefs.getString("$account.failure", "") ?: ""
    val detail get() = prefs.getString("$account.detail", "") ?: ""

    /** The user confirmed the deletions held back. */
    var confirmDeletes: Boolean
        get() = prefs.getBoolean("$account.confirm", false)
        set(v) = prefs.edit().putBoolean("$account.confirm", v).apply()

    /** The user asked to put back the contacts whose deletion was held back. */
    var restoreDeletes: Boolean
        get() = prefs.getBoolean("$account.restore", false)
        set(v) = prefs.edit().putBoolean("$account.restore", v).apply()

    /** When Proton first failed to be reached since the last success; 0 if it was reached. */
    var unreachableSince: Long
        get() = prefs.getLong("$account.unreachable", 0L)
        set(v) = prefs.edit().putLong("$account.unreachable", v).apply()

    /** When the phone's contacts service first refused since the last success; 0 if it did not. */
    var phoneRefusedSince: Long
        get() = prefs.getLong("$account.phonerefused", 0L)
        set(v) = prefs.edit().putLong("$account.phonerefused", v).apply()

    fun started() = prefs.edit().putBoolean("$account.running", true).apply()

    fun succeeded(c: ContactsWriter.Counts) = prefs.edit()
        .putBoolean("$account.running", false)
        .putLong("$account.time", System.currentTimeMillis())
        .putInt("$account.contacts", c.total)
        .putInt("$account.added", c.added)
        .putInt("$account.changed", c.changed)
        .putInt("$account.removed", c.removed)
        .putInt("$account.sent", c.sent)
        .putInt("$account.conflicts", c.conflicts)
        .putInt("$account.held", c.held)
        .putString("$account.refused", c.refused.joinToString("\n"))
        .putString("$account.failure", "")
        .putString("$account.detail", "")
        .putLong("$account.unreachable", 0L)
        .putLong("$account.phonerefused", 0L)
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
