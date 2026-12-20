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
 * Synchronises the contacts of a Proton account with the phone, both
 * ways. Each deletion sent to Proton leaves a copy in the trash first.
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
            Notifier.afterFailure(context, account, Mobile.FailSession, null)
            return
        }

        val bridge = Core.bridge(context)
        val b = try {
            bridge.openBook(slug)
        } catch (e: Exception) {
            fail(account, syncResult, status, bridge.lastFailure(), e)
            return
        }
        book = b
        try {
            val deletions = ContactsWriter.Deletions(
                Accounts.deleteLimit(context), status.confirmDeletes, status.restoreDeletes
            )
            val counts = ContactsWriter(account, provider).sync(b, deletions)
            // The answer about held deletions is used once.
            if (deletions.confirmed) status.confirmDeletes = false
            if (deletions.restore) status.restoreDeletes = false
            status.succeeded(counts)
            Notifier.afterSuccess(context, account, counts)
            syncResult.stats.numInserts += counts.added
            syncResult.stats.numUpdates += counts.changed
            syncResult.stats.numDeletes += counts.removed
            bridge.purgeTrash()
        } catch (e: Exception) {
            // A failure of the phone's contacts service is not one of the
            // Go part, whose last failure may date from an earlier call.
            val kind = if (fromContactsService(e)) FAIL_PHONE else b.lastFailure().ifEmpty { Mobile.FailOther }
            fail(account, syncResult, status, kind, e)
        } finally {
            b.close()
            book = null
        }
    }

    /** A network failure is retried by Android; a session failure waits for a new sign-in. */
    private fun fail(account: Account, syncResult: SyncResult, status: SyncStatus, kind: String, e: Exception) {
        when (kind) {
            // The contacts service may only have been busy: tried again too.
            Mobile.FailNetwork, FAIL_PHONE -> syncResult.stats.numIoExceptions++
            Mobile.FailSession -> syncResult.stats.numAuthExceptions++
            else -> syncResult.databaseError = true
        }
        status.failed(kind, e.message)
        Notifier.afterFailure(context, account, kind, e.message)
    }

    /** Whether e came from the phone's contacts service rather than from Proton. */
    private fun fromContactsService(e: Exception): Boolean =
        e is android.os.RemoteException ||
            e is android.content.OperationApplicationException ||
            e is android.database.SQLException

    companion object {
        /** The phone's contacts service refused a change, or could not take it. */
        const val FAIL_PHONE = "phone"
    }

    override fun onSyncCanceled() {
        book?.close()
        super.onSyncCanceled()
    }
}
