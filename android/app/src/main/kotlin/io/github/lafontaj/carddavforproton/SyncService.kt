package io.github.lafontaj.carddavforproton

import android.accounts.Account
import android.app.Service
import android.content.AbstractThreadedSyncAdapter
import android.content.ContentProviderClient
import android.content.Context
import android.content.Intent
import android.content.SyncResult
import android.os.Bundle
import android.os.IBinder
import io.github.lafontaj.mobile.Book
import io.github.lafontaj.mobile.Mobile

/** Android runs the synchronisation through this service, with the network granted. */
class SyncService : Service() {
    private val adapter by lazy { SyncAdapter(applicationContext) }
    override fun onBind(intent: Intent?): IBinder? = adapter.syncAdapterBinder
}

/**
 * Copies the contacts of a Proton account into the phone, read-only:
 * Proton is the reference, and a change made on the phone is replaced at
 * the next synchronisation.
 */
class SyncAdapter(context: Context) : AbstractThreadedSyncAdapter(context, true, false) {
    @Volatile private var book: Book? = null

    override fun onPerformSync(
        account: Account, extras: Bundle?, authority: String?,
        provider: ContentProviderClient, syncResult: SyncResult
    ) {
        val status = SyncStatus(context, account.name)
        status.started()

        val slug = Accounts.slug(context, account)
        if (slug == null) {
            syncResult.stats.numAuthExceptions++
            status.failed(Mobile.FailSession, null)
            return
        }

        val bridge = Core.bridge(context)
        val b = try {
            bridge.openBook(slug)
        } catch (e: Exception) {
            fail(syncResult, status, bridge.lastFailure(), e)
            return
        }
        book = b
        try {
            val counts = ContactsWriter(account, provider).sync(b)
            status.succeeded(counts.total, counts.added, counts.changed, counts.removed)
            syncResult.stats.numInserts += counts.added
            syncResult.stats.numUpdates += counts.changed
            syncResult.stats.numDeletes += counts.removed
        } catch (e: Exception) {
            val kind = b.lastFailure().ifEmpty { Mobile.FailOther }
            fail(syncResult, status, kind, e)
        } finally {
            b.close()
            book = null
        }
    }

    /** A network failure is retried by Android; a session failure waits for a new sign-in. */
    private fun fail(syncResult: SyncResult, status: SyncStatus, kind: String, e: Exception) {
        when (kind) {
            Mobile.FailNetwork -> syncResult.stats.numIoExceptions++
            Mobile.FailSession -> syncResult.stats.numAuthExceptions++
            else -> syncResult.databaseError = true
        }
        status.failed(kind, e.message)
    }

    override fun onSyncCanceled() {
        book?.close()
        super.onSyncCanceled()
    }
}
