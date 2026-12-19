package io.github.lafontaj.carddavforproton

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/** The buttons of the notification about deletions held back. */
class NotificationActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val name = intent.getStringExtra(Notifier.EXTRA_ACCOUNT) ?: return
        val account = Accounts.all(context).firstOrNull { it.name == name } ?: return
        val status = SyncStatus(context, name)
        when (intent.action) {
            Notifier.ACTION_CONFIRM -> status.confirmDeletes = true
            Notifier.ACTION_RESTORE -> status.restoreDeletes = true
            else -> return
        }
        Notifier.answered(context, name)
        Accounts.syncNow(account)
    }
}
