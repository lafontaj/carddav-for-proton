package io.github.lafontaj.carddavforproton

import android.Manifest
import android.accounts.Account
import android.app.Activity
import android.app.AlertDialog
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.text.SpannableString
import android.text.Spanned
import android.text.format.DateUtils
import android.text.style.ForegroundColorSpan
import android.view.View
import android.widget.AdapterView
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Spinner
import android.widget.TextView
import io.github.lafontaj.mobile.Login
import io.github.lafontaj.mobile.Mobile
import org.json.JSONArray
import kotlin.concurrent.thread

/**
 * The screen: the Proton accounts linked to this phone, their last
 * synchronisation, and how often Android synchronises them.
 */
class MainActivity : Activity() {
    private lateinit var status: TextView
    private lateinit var signIn: Button
    private lateinit var accountsBox: LinearLayout
    private lateinit var intro: TextView
    private var pad = 0

    // Set by the thread that waits, read by onResume on the screen's thread.
    @Volatile private var login: Login? = null

    private val bridge by lazy { Core.bridge(this) }

    private val statusListener = SharedPreferences.OnSharedPreferenceChangeListener { _, _ ->
        runOnUiThread { showAccounts() }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        pad = (16 * resources.displayMetrics.density).toInt()

        val layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(pad, pad, pad, pad)
        }
        intro = TextView(this)
        layout.addView(intro)
        signIn = Button(this).apply {
            setOnClickListener { askPermissionThenSignIn() }
        }
        layout.addView(signIn)
        status = TextView(this).apply { setPadding(0, pad / 2, 0, pad / 2) }
        layout.addView(status)

        layout.addView(heading(R.string.accounts_title))
        accountsBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        layout.addView(accountsBox)

        layout.addView(heading(R.string.settings_title, 20f))
        layout.addView(heading(R.string.interval_title))
        layout.addView(intervalChoice())

        layout.addView(heading(R.string.delete_limit_title))
        layout.addView(choice(
            Accounts.DELETE_LIMITS, Accounts.deleteLimit(this),
            { n -> getString(R.string.delete_limit_value, n) },
            { n -> Accounts.setDeleteLimit(this, n) }
        ))

        layout.addView(heading(R.string.trash_days_title))
        layout.addView(choice(
            Accounts.TRASH_DAYS, bridge.trashKeepDays().toInt(),
            { n -> Accounts.trashDaysLabel(this, n) },
            { n -> thread { try { bridge.setTrashKeepDays(n.toLong()) } catch (_: Exception) {} } }
        ))

        layout.addView(TextView(this).apply {
            val built = DateUtils.formatDateTime(
                this@MainActivity, BuildConfig.BUILD_TIME,
                DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_TIME or DateUtils.FORMAT_ABBREV_MONTH
            )
            text = getString(R.string.version, BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE, built, Mobile.version())
            setPadding(0, pad, 0, 0)
        })

        val root = ScrollView(this).apply { addView(layout) }
        // Since Android 15 the screen runs under the status and navigation
        // bars: keep the content clear of them.
        root.setOnApplyWindowInsetsListener { view, insets ->
            @Suppress("DEPRECATION")
            view.setPadding(
                insets.systemWindowInsetLeft, insets.systemWindowInsetTop,
                insets.systemWindowInsetRight, insets.systemWindowInsetBottom
            )
            insets
        }
        setContentView(root)

        forgetUnattachedBooks()
        askNotificationsOnce()
    }

    private fun heading(res: Int, size: Float = 18f) = TextView(this).apply {
        text = getString(res)
        textSize = size
        setPadding(0, pad, 0, pad / 2)
    }

    /** A list of values, of which the current one is shown, that calls set when another is picked. */
    private fun choice(values: IntArray, current: Int, label: (Int) -> String, set: (Int) -> Unit): Spinner {
        var shown = values.indexOf(current).coerceAtLeast(0)
        return Spinner(this).apply {
            adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_spinner_dropdown_item, values.map(label))
            setSelection(shown)
            onItemSelectedListener = object : AdapterView.OnItemSelectedListener {
                override fun onItemSelected(parent: AdapterView<*>?, view: View?, position: Int, id: Long) {
                    if (position != shown) {
                        shown = position
                        set(values[position])
                    }
                }
                override fun onNothingSelected(parent: AdapterView<*>?) {}
            }
        }
    }

    private fun intervalChoice(): Spinner {
        val values = Accounts.INTERVALS
        val labels = values.map { m ->
            if (m < 60) getString(R.string.every_minutes, m)
            else resources.getQuantityString(R.plurals.every_hours, m / 60, m / 60)
        }
        return Spinner(this).apply {
            adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_spinner_dropdown_item, labels)
            setSelection(values.indexOf(Accounts.interval(this@MainActivity)).coerceAtLeast(0))
            onItemSelectedListener = object : AdapterView.OnItemSelectedListener {
                override fun onItemSelected(parent: AdapterView<*>?, view: View?, position: Int, id: Long) {
                    if (values[position] != Accounts.interval(this@MainActivity)) {
                        Accounts.setInterval(this@MainActivity, values[position])
                    }
                }
                override fun onNothingSelected(parent: AdapterView<*>?) {}
            }
        }
    }

    /** Lists the linked accounts with their last synchronisation. */
    private fun showAccounts() {
        accountsBox.removeAllViews()
        val accounts = Accounts.all(this)
        // Once an account is linked, a shorter text and a button that says what it does.
        intro.text = getString(if (accounts.isEmpty()) R.string.intro else R.string.intro_linked)
        signIn.text = getString(if (accounts.isEmpty()) R.string.sign_in else R.string.add_account)
        if (accounts.isEmpty()) {
            accountsBox.addView(TextView(this).apply { text = getString(R.string.no_accounts) })
            return
        }
        for (account in accounts) {
            val st = SyncStatus(this@MainActivity, account.name)
            accountsBox.addView(TextView(this).apply {
                text = withDot(account.name, st)
                textSize = 16f
                setPadding(0, pad / 2, 0, 0)
            })
            accountsBox.addView(TextView(this).apply { text = describe(st) })
            if (st.held > 0 && !st.running) {
                accountsBox.addView(TextView(this).apply {
                    text = resources.getQuantityString(R.plurals.held_deletes, st.held, st.held)
                    setPadding(0, pad / 2, 0, 0)
                })
                val answer = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
                answer.addView(Button(this).apply {
                    text = getString(R.string.held_confirm)
                    setOnClickListener {
                        st.confirmDeletes = true
                        Notifier.answered(this@MainActivity, account.name)
                        Accounts.syncNow(account)
                    }
                })
                answer.addView(Button(this).apply {
                    text = getString(R.string.held_restore)
                    setOnClickListener {
                        st.restoreDeletes = true
                        Notifier.answered(this@MainActivity, account.name)
                        Accounts.syncNow(account)
                    }
                })
                accountsBox.addView(answer)
            }
            val buttons = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
            buttons.addView(Button(this).apply {
                text = getString(R.string.sync_now)
                setOnClickListener { Accounts.syncNow(account) }
            })
            buttons.addView(Button(this).apply {
                text = getString(R.string.trash)
                setOnClickListener {
                    startActivity(Intent(this@MainActivity, TrashActivity::class.java)
                        .putExtra(TrashActivity.EXTRA_ACCOUNT, account.name))
                }
            })
            accountsBox.addView(buttons)
            accountsBox.addView(Button(this).apply {
                text = getString(R.string.remove)
                setOnClickListener { confirmRemove(account) }
            })
        }
    }

    /**
     * The account's name after a dot: green when the last synchronisation
     * went through, red when it failed, grey before the first one. The
     * colour only repeats the status written below it.
     */
    private fun withDot(name: String, s: SyncStatus): CharSequence {
        val colour = when {
            s.time == 0L -> 0xFF9E9E9E.toInt()
            s.failure.isEmpty() -> 0xFF43A047.toInt()
            else -> 0xFFE53935.toInt()
        }
        return SpannableString("● $name").apply {
            setSpan(ForegroundColorSpan(colour), 0, 1, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
        }
    }

    private fun describe(s: SyncStatus): String {
        if (s.running) return getString(R.string.status_running)
        if (s.time == 0L) return getString(R.string.status_never)
        val time = DateUtils.formatDateTime(
            this, s.time, DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_TIME or DateUtils.FORMAT_ABBREV_MONTH
        )
        return when (s.failure) {
            "" -> {
                val contacts = resources.getQuantityString(R.plurals.contacts, s.contacts, s.contacts)
                var text = if (s.added + s.changed + s.removed + s.sent == 0) {
                    getString(R.string.status_unchanged, time, contacts)
                } else {
                    getString(R.string.status_ok, time, contacts, s.added, s.changed, s.removed, s.sent)
                }
                if (s.conflicts > 0) text += "\n" + resources.getQuantityString(R.plurals.conflicts, s.conflicts, s.conflicts)
                val refused = s.refused
                if (refused.isNotEmpty()) {
                    text += "\n" + resources.getQuantityString(R.plurals.refused, refused.size, refused.size, refused.joinToString("; "))
                }
                text
            }
            Mobile.FailNetwork -> getString(R.string.status_failed, time, getString(R.string.fail_network))
            Mobile.FailSession -> getString(R.string.status_failed, time, getString(R.string.fail_session))
            SyncAdapter.FAIL_PHONE -> getString(R.string.status_failed, time, getString(R.string.fail_phone))
            else -> getString(R.string.status_failed, time, getString(R.string.fail_other, s.detail))
        }
    }

    private fun confirmRemove(account: Account) {
        AlertDialog.Builder(this)
            .setMessage(getString(R.string.remove_confirm, account.name))
            .setPositiveButton(R.string.remove) { _, _ ->
                thread {
                    Accounts.slug(this, account)?.let { slug ->
                        try {
                            bridge.logout(slug)
                        } catch (_: Exception) {
                            // The session expires at Proton on its own.
                        }
                    }
                    Accounts.remove(this, account)
                    runOnUiThread { showAccounts() }
                }
            }
            .setNegativeButton(android.R.string.cancel, null)
            .show()
    }

    private fun askPermissionThenSignIn() {
        val contacts = arrayOf(Manifest.permission.READ_CONTACTS, Manifest.permission.WRITE_CONTACTS)
        val missing = (contacts + notificationPermission()).filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isEmpty()) {
            startSignIn()
        } else {
            requestPermissions(missing.toTypedArray(), REQUEST_CONTACTS)
        }
    }

    /** Notifications need a permission since Android 13. */
    private fun notificationPermission(): Array<String> =
        if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.POST_NOTIFICATIONS) else emptyArray()

    /**
     * An account linked before the notifications existed: ask once for the
     * permission. Refused, everything stays visible in the application.
     */
    private fun askNotificationsOnce() {
        val prefs = getSharedPreferences("settings", MODE_PRIVATE)
        val perm = notificationPermission()
        if (perm.isEmpty() || Accounts.all(this).isEmpty() || prefs.getBoolean("asked_notifications", false)) return
        if (checkSelfPermission(perm[0]) == PackageManager.PERMISSION_GRANTED) return
        prefs.edit().putBoolean("asked_notifications", true).apply()
        requestPermissions(perm, REQUEST_NOTIFICATIONS)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != REQUEST_CONTACTS) return
        // The contacts are needed; the notifications are not.
        val contactsGranted = permissions.indices.filter { permissions[it] != Manifest.permission.POST_NOTIFICATIONS }
            .all { grantResults.getOrNull(it) == PackageManager.PERMISSION_GRANTED }
        if (grantResults.isNotEmpty() && contactsGranted) {
            startSignIn()
        } else {
            status.text = getString(R.string.permission_needed)
        }
    }

    private fun startSignIn() {
        signIn.isEnabled = false
        status.text = getString(R.string.waiting)
        thread {
            try {
                val slug = Mobile.newSlug()
                val l = bridge.startLogin(slug, getString(R.string.book_name))
                login = l
                runOnUiThread { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(l.url()))) }
                val result = l.finish()
                val name = result.account.ifEmpty { getString(R.string.book_name) }
                val replaced = Accounts.attach(this, name, slug)
                replaced?.let {
                    try {
                        bridge.logout(it)
                    } catch (_: Exception) {
                        // The previous session expires at Proton on its own.
                    }
                }
                Accounts.all(this).firstOrNull { it.name == name }?.let { Accounts.syncNow(it) }
                runOnUiThread {
                    status.text = getString(R.string.signed_in, name)
                    signIn.isEnabled = true
                    showAccounts()
                }
            } catch (e: Exception) {
                runOnUiThread {
                    status.text = getString(R.string.failed, e.message)
                    signIn.isEnabled = true
                }
            } finally {
                login = null
            }
        }
    }

    /**
     * A book with no account left (a sign-in cut short, an account removed
     * while the application was not running): close its session.
     */
    private fun forgetUnattachedBooks() {
        thread {
            try {
                val attached = Accounts.all(this).mapNotNull { Accounts.slug(this, it) }.toSet()
                val books = JSONArray(bridge.books())
                for (i in 0 until books.length()) {
                    val slug = books.getJSONObject(i).getString("slug")
                    if (slug !in attached) {
                        try {
                            bridge.logout(slug)
                        } catch (_: Exception) {
                        }
                    }
                }
            } catch (_: Exception) {
            }
        }
    }

    // Since Android 15 an application in the background loses the network a
    // few seconds after the browser comes in front, so the wait could not
    // see the sign-in finish. Coming back, look at once.
    override fun onResume() {
        super.onResume()
        login?.poke()
        SyncStatus.prefs(this).registerOnSharedPreferenceChangeListener(statusListener)
        showAccounts()
    }

    override fun onPause() {
        SyncStatus.prefs(this).unregisterOnSharedPreferenceChangeListener(statusListener)
        super.onPause()
    }

    override fun onDestroy() {
        login?.cancel()
        super.onDestroy()
    }

    companion object {
        private const val REQUEST_CONTACTS = 1
        private const val REQUEST_NOTIFICATIONS = 2
    }
}
