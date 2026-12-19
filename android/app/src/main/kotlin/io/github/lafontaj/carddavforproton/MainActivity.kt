package io.github.lafontaj.carddavforproton

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import io.github.lafontaj.mobile.Bridge
import io.github.lafontaj.mobile.Login
import io.github.lafontaj.mobile.Mobile
import kotlin.concurrent.thread

/** The first screen: sign in to Proton and count the contacts. */
class MainActivity : Activity() {
    private lateinit var status: TextView
    private lateinit var signIn: Button
    // Set by the thread that waits, read by onResume on the screen's thread.
    @Volatile private var login: Login? = null
    private val bridge by lazy { Bridge(filesDir.absolutePath, KeystoreSecrets(this)) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        Mobile.setLanguage("auto")

        val pad = (16 * resources.displayMetrics.density).toInt()
        val layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(pad, pad, pad, pad)
        }
        layout.addView(TextView(this).apply { text = getString(R.string.intro) })
        signIn = Button(this).apply {
            text = getString(R.string.sign_in)
            setOnClickListener { startSignIn() }
        }
        layout.addView(signIn)
        status = TextView(this).apply { setPadding(0, pad, 0, pad) }
        layout.addView(status)
        layout.addView(TextView(this).apply { text = getString(R.string.version, Mobile.version()) })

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
    }

    private fun startSignIn() {
        signIn.isEnabled = false
        status.text = getString(R.string.waiting)
        thread {
            try {
                val l = bridge.startLogin("proton", getString(R.string.book_name))
                login = l
                runOnUiThread { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(l.url()))) }
                val result = l.finish()
                runOnUiThread {
                    status.text = getString(R.string.signed_in, result.account, result.contacts)
                    signIn.isEnabled = true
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

    // Since Android 15 an application in the background loses the network a
    // few seconds after the browser comes in front, so the wait could not
    // see the sign-in finish. Coming back, look at once.
    override fun onResume() {
        super.onResume()
        login?.poke()
    }

    override fun onDestroy() {
        login?.cancel()
        super.onDestroy()
    }
}
