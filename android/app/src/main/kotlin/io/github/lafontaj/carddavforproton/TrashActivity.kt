package io.github.lafontaj.carddavforproton

import android.accounts.Account
import android.app.Activity
import android.app.AlertDialog
import android.os.Bundle
import android.text.format.DateUtils
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONArray
import kotlin.concurrent.thread

/**
 * The trash of one account: a copy of each contact deleted from the phone,
 * and of each version of the phone that lost a conflict. A copy can be
 * restored (created again at Proton) or removed for good.
 */
class TrashActivity : Activity() {
    private lateinit var account: Account
    private lateinit var slug: String
    private lateinit var list: LinearLayout
    private lateinit var status: TextView
    private lateinit var empty: Button
    private var pad = 0

    // A restore in progress: the buttons wait for it, so that restores
    // follow one another instead of running at once.
    private var busy = false
    private val bridge by lazy { Core.bridge(this) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val name = intent.getStringExtra(EXTRA_ACCOUNT)
        val found = Accounts.all(this).firstOrNull { it.name == name }
        val s = found?.let { Accounts.slug(this, it) }
        if (found == null || s == null) {
            finish()
            return
        }
        account = found
        slug = s
        title = getString(R.string.trash_title, account.name)
        pad = (16 * resources.displayMetrics.density).toInt()

        val layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(pad, pad, pad, pad)
        }
        layout.addView(TextView(this).apply {
            text = getString(R.string.trash_intro, Accounts.trashDaysLabel(this@TrashActivity, bridge.trashKeepDays().toInt()))
        })
        status = TextView(this).apply { setPadding(0, pad / 2, 0, pad / 2) }
        layout.addView(status)
        list = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        layout.addView(list)
        empty = Button(this).apply {
            text = getString(R.string.trash_empty)
            setOnClickListener { confirmEmpty() }
        }
        layout.addView(empty)

        val root = ScrollView(this).apply { addView(layout) }
        root.setOnApplyWindowInsetsListener { view, insets ->
            @Suppress("DEPRECATION")
            view.setPadding(
                insets.systemWindowInsetLeft, insets.systemWindowInsetTop,
                insets.systemWindowInsetRight, insets.systemWindowInsetBottom
            )
            insets
        }
        setContentView(root)
        show()
    }

    private fun items(): JSONArray = try {
        JSONArray(bridge.trash(slug))
    } catch (e: Exception) {
        status.text = e.message
        JSONArray()
    }

    private fun show() {
        empty.isEnabled = !busy
        list.removeAllViews()
        val items = items()
        if (items.length() == 0) {
            list.addView(TextView(this).apply { text = getString(R.string.trash_none) })
            return
        }
        // Newest first.
        for (i in items.length() - 1 downTo 0) {
            val item = items.getJSONObject(i)
            val id = item.getString("id")
            val name = item.getString("name")
            val when_ = DateUtils.formatDateTime(
                this, item.getLong("deleted"),
                DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_TIME or DateUtils.FORMAT_ABBREV_MONTH
            )
            list.addView(TextView(this).apply {
                text = name
                textSize = 16f
                setPadding(0, pad / 2, 0, 0)
            })
            list.addView(TextView(this).apply { text = getString(R.string.trash_deleted_at, when_) })
            val buttons = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
            buttons.addView(Button(this).apply {
                text = getString(R.string.trash_restore)
                isEnabled = !busy
                setOnClickListener { restore(id) }
            })
            buttons.addView(Button(this).apply {
                text = getString(R.string.trash_remove)
                isEnabled = !busy
                setOnClickListener { confirmRemove(id, name) }
            })
            list.addView(buttons)
        }
    }

    /** Creates the contact again at Proton; the next synchronisation brings it to the phone. */
    private fun restore(id: String) {
        if (busy) return
        busy = true
        status.text = getString(R.string.trash_restoring)
        show()
        thread {
            val message = try {
                val book = bridge.openBook(slug)
                try {
                    book.restore(id)
                } finally {
                    book.close()
                }
                Accounts.syncNow(account)
                getString(R.string.trash_restored)
            } catch (e: Exception) {
                getString(R.string.failed_action, e.message)
            }
            runOnUiThread {
                busy = false
                status.text = message
                show()
            }
        }
    }

    private fun confirmRemove(id: String, name: String) {
        AlertDialog.Builder(this)
            .setMessage(getString(R.string.trash_remove_confirm, name))
            .setPositiveButton(R.string.trash_remove) { _, _ ->
                try {
                    bridge.trashRemove(slug, id)
                } catch (e: Exception) {
                    status.text = getString(R.string.failed_action, e.message)
                }
                show()
            }
            .setNegativeButton(android.R.string.cancel, null)
            .show()
    }

    private fun confirmEmpty() {
        val items = items()
        if (items.length() == 0) return
        AlertDialog.Builder(this)
            .setMessage(resources.getQuantityString(R.plurals.trash_empty_confirm, items.length(), items.length()))
            .setPositiveButton(R.string.trash_empty) { _, _ ->
                try {
                    for (i in 0 until items.length()) bridge.trashRemove(slug, items.getJSONObject(i).getString("id"))
                } catch (e: Exception) {
                    status.text = getString(R.string.failed_action, e.message)
                }
                show()
            }
            .setNegativeButton(android.R.string.cancel, null)
            .show()
    }

    companion object {
        const val EXTRA_ACCOUNT = "account"
    }
}
