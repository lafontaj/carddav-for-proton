package io.github.lafontaj.carddavforproton

import android.accounts.Account
import android.accounts.AccountManager
import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.os.Bundle
import android.provider.ContactsContract

/**
 * The Android accounts of this application: one per Proton account,
 * named after its address. The account holds no secret, only the short
 * name of its book in the Go part.
 */
object Accounts {
    const val TYPE = "io.github.lafontaj.carddavforproton"
    const val KEY_SLUG = "slug"
    const val AUTHORITY = ContactsContract.AUTHORITY

    private const val PREFS = "settings"
    private const val KEY_INTERVAL = "interval_minutes"
    const val DEFAULT_INTERVAL = 60
    val INTERVALS = intArrayOf(15, 30, 60, 120, 240, 720)

    private const val KEY_DELETE_LIMIT = "delete_limit"
    const val DEFAULT_DELETE_LIMIT = 10
    val DELETE_LIMITS = intArrayOf(5, 10, 25, 50, 100)

    /**
     * Above this many deletions in one synchronisation, none is sent to
     * Proton until the user confirms them in the application.
     */
    fun deleteLimit(context: Context): Int =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getInt(KEY_DELETE_LIMIT, DEFAULT_DELETE_LIMIT)

    val TRASH_DAYS = intArrayOf(7, 30, 90, 180, 365, 0)

    /** "90 days", or "forever" for 0. */
    fun trashDaysLabel(context: Context, days: Int): String =
        if (days == 0) context.getString(R.string.trash_forever)
        else context.resources.getQuantityString(R.plurals.days, days, days)

    fun setDeleteLimit(context: Context, n: Int) =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putInt(KEY_DELETE_LIMIT, n).apply()

    fun all(context: Context): Array<Account> = AccountManager.get(context).getAccountsByType(TYPE)

    fun slug(context: Context, account: Account): String? =
        AccountManager.get(context).getUserData(account, KEY_SLUG)

    /**
     * Records a signed-in book under the account of its address. Signing
     * in again to the same Proton account keeps the account and its
     * contacts and returns the book it replaces, whose session the caller
     * closes.
     */
    fun attach(context: Context, name: String, slug: String): String? {
        val am = AccountManager.get(context)
        all(context).firstOrNull { it.name == name }?.let { existing ->
            val old = am.getUserData(existing, KEY_SLUG)
            am.setUserData(existing, KEY_SLUG, slug)
            schedule(context, existing)
            return old?.takeIf { it != slug }
        }
        val account = Account(name, TYPE)
        am.addAccountExplicitly(account, null, Bundle().apply { putString(KEY_SLUG, slug) })
        // Show the contacts of the account in the Contacts application.
        val values = ContentValues().apply {
            put(ContactsContract.Settings.ACCOUNT_NAME, account.name)
            put(ContactsContract.Settings.ACCOUNT_TYPE, account.type)
            put(ContactsContract.Settings.UNGROUPED_VISIBLE, 1)
            put(ContactsContract.Settings.SHOULD_SYNC, 1)
        }
        context.contentResolver.insert(
            ContactsContract.Settings.CONTENT_URI.buildUpon()
                .appendQueryParameter(ContactsContract.CALLER_IS_SYNCADAPTER, "true").build(),
            values
        )
        ContentResolver.setIsSyncable(account, AUTHORITY, 1)
        ContentResolver.setSyncAutomatically(account, AUTHORITY, true)
        schedule(context, account)
        return null
    }

    fun syncNow(account: Account) {
        ContentResolver.requestSync(account, AUTHORITY, Bundle().apply {
            putBoolean(ContentResolver.SYNC_EXTRAS_MANUAL, true)
            putBoolean(ContentResolver.SYNC_EXTRAS_EXPEDITED, true)
        })
    }

    fun interval(context: Context): Int =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getInt(KEY_INTERVAL, DEFAULT_INTERVAL)

    fun setInterval(context: Context, minutes: Int) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putInt(KEY_INTERVAL, minutes).apply()
        all(context).forEach { schedule(context, it) }
    }

    /** Sets the periodic synchronisation; it replaces the previous one. */
    private fun schedule(context: Context, account: Account) {
        ContentResolver.addPeriodicSync(account, AUTHORITY, Bundle.EMPTY, interval(context) * 60L)
    }

    /** Removes the account; Android then removes its contacts from the phone. */
    fun remove(context: Context, account: Account) {
        AccountManager.get(context).removeAccountExplicitly(account)
        SyncStatus(context, account.name).forget()
    }
}
