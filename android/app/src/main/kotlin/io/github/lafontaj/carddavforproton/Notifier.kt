package io.github.lafontaj.carddavforproton

import android.accounts.Account
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager

/**
 * The notifications: only what asks the user to act or to know, never a
 * synchronisation that went well. Each kind has its own channel, which
 * the user can turn off in the phone's settings; each account has its
 * own notification of each kind, replaced rather than repeated.
 */
object Notifier {
    private const val HELD = "held"
    private const val CONFLICT = "conflict"
    private const val SESSION = "session"
    private const val FAILURE = "failure"

    /**
     * How long Proton may stay unreachable, or the phone's contacts service
     * keep refusing, before the user is told. Android tries again on its
     * own; a failure that passes is not worth a notification.
     */
    const val UNREACHABLE_NOTICE_MS = 2 * 60 * 60 * 1000L

    const val ACTION_CONFIRM = "io.github.lafontaj.carddavforproton.CONFIRM_DELETES"
    const val ACTION_RESTORE = "io.github.lafontaj.carddavforproton.RESTORE_DELETES"
    const val EXTRA_ACCOUNT = "account"

    private fun manager(context: Context) = context.getSystemService(NotificationManager::class.java)

    private fun channels(context: Context) {
        val m = manager(context)
        listOf(
            HELD to R.string.channel_held,
            CONFLICT to R.string.channel_conflict,
            SESSION to R.string.channel_session,
            FAILURE to R.string.channel_failure,
        ).forEach { (id, name) ->
            m.createNotificationChannel(NotificationChannel(id, context.getString(name), NotificationManager.IMPORTANCE_DEFAULT))
        }
    }

    /** One identifier per account and kind, so that a notification replaces the previous one. */
    private fun id(account: String, kind: String) = (account + "/" + kind).hashCode()

    private fun open(context: Context, account: String, intent: Intent, kind: String): PendingIntent =
        PendingIntent.getActivity(
            context, id(account, kind), intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

    private fun action(context: Context, account: String, what: String): PendingIntent =
        PendingIntent.getBroadcast(
            context, id(account, what),
            Intent(context, NotificationActionReceiver::class.java).setAction(what).putExtra(EXTRA_ACCOUNT, account),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

    private fun post(context: Context, account: String, kind: String, text: String, tap: PendingIntent,
                     actions: List<Notification.Action> = emptyList()) {
        channels(context)
        val b = Notification.Builder(context, kind)
            .setSmallIcon(R.drawable.ic_notify)
            .setContentTitle(account)
            .setContentText(text)
            .setStyle(Notification.BigTextStyle().bigText(text))
            .setContentIntent(tap)
            .setAutoCancel(true)
            .setOnlyAlertOnce(true)
        actions.forEach { b.addAction(it) }
        try {
            manager(context).notify(id(account, kind), b.build())
        } catch (_: SecurityException) {
            // Notifications refused: everything stays visible in the application.
        }
    }

    private fun cancel(context: Context, account: String, kind: String) =
        manager(context).cancel(id(account, kind))

    private fun mainScreen(context: Context) =
        Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)

    /** After a synchronisation that went through. */
    fun afterSuccess(context: Context, account: Account, c: ContactsWriter.Counts) {
        val name = account.name
        cancel(context, name, SESSION)
        cancel(context, name, FAILURE)

        if (c.held > 0) {
            post(
                context, name, HELD,
                context.resources.getQuantityString(R.plurals.held_deletes, c.held, c.held),
                open(context, name, mainScreen(context), HELD),
                listOf(
                    Notification.Action.Builder(null, context.getString(R.string.held_confirm), action(context, name, ACTION_CONFIRM)).build(),
                    Notification.Action.Builder(null, context.getString(R.string.held_restore), action(context, name, ACTION_RESTORE)).build(),
                )
            )
        } else {
            cancel(context, name, HELD)
        }

        if (c.conflicts > 0) {
            val text = if (c.conflicts == 1 && c.conflictNames.size == 1) {
                context.getString(R.string.notify_conflict_one, c.conflictNames[0])
            } else {
                context.resources.getQuantityString(R.plurals.conflicts, c.conflicts, c.conflicts)
            }
            val trash = Intent(context, TrashActivity::class.java)
                .putExtra(TrashActivity.EXTRA_ACCOUNT, name)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            post(context, name, CONFLICT, text, open(context, name, trash, CONFLICT))
        }

        // Proton refused some contacts: said on the failure channel, which
        // the line above has just cleared, with their names to correct.
        if (c.refused.isNotEmpty()) {
            post(
                context, name, FAILURE,
                context.resources.getQuantityString(R.plurals.refused, c.refused.size, c.refused.size, c.refused.joinToString("; ")),
                open(context, name, mainScreen(context), FAILURE)
            )
        }
    }

    /**
     * Whether Android lets this application use a network now. The active
     * network is null when there is none, and when Android blocks it for
     * the application, as it does in the background while the phone rests.
     */
    private fun hasNetwork(context: Context): Boolean {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return true
        return try {
            cm.activeNetwork != null
        } catch (_: SecurityException) {
            true
        }
    }

    /** After a synchronisation that failed; kind is that of the Go part. */
    fun afterFailure(context: Context, account: Account, kind: String, message: String?) {
        val name = account.name
        val status = SyncStatus(context, name)
        when (kind) {
            io.github.lafontaj.mobile.Mobile.FailNetwork -> {
                // Android takes the network from an application left in the
                // background while the phone rests: Proton was not
                // unreachable, the phone was. Such a failure does not count;
                // Android tries again later.
                if (!hasNetwork(context)) {
                    status.unreachableSince = 0L
                    return
                }
                val now = System.currentTimeMillis()
                val since = status.unreachableSince.takeIf { it > 0 } ?: now.also { status.unreachableSince = it }
                if (now - since >= UNREACHABLE_NOTICE_MS) {
                    post(context, name, FAILURE, context.getString(R.string.notify_unreachable), open(context, name, mainScreen(context), FAILURE))
                }
            }
            io.github.lafontaj.mobile.Mobile.FailSession ->
                post(context, name, SESSION, context.getString(R.string.fail_session), open(context, name, mainScreen(context), SESSION))
            SyncAdapter.FAIL_PHONE -> {
                // The contacts service of a phone left resting may refuse a
                // write for a while; the next try usually goes through.
                val now = System.currentTimeMillis()
                val since = status.phoneRefusedSince.takeIf { it > 0 } ?: now.also { status.phoneRefusedSince = it }
                if (now - since >= UNREACHABLE_NOTICE_MS) {
                    post(context, name, FAILURE, context.getString(R.string.fail_phone), open(context, name, mainScreen(context), FAILURE))
                }
            }
            else ->
                post(context, name, FAILURE, context.getString(R.string.notify_failure, message ?: ""), open(context, name, mainScreen(context), FAILURE))
        }
    }

    /** The user answered from the notification or from the application. */
    fun answered(context: Context, account: String) = cancel(context, account, HELD)
}
