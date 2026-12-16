package dev.kit.console

import android.annotation.SuppressLint
import android.app.Activity
import android.content.Context
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.view.ViewGroup
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.LinearLayout
import android.widget.TextView
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Zero Trust device enrollment for the built-in WARP client (kit module private-network).
 *
 * Opened by hatch://warp-enroll?team=TEAM. Loads https://TEAM.cloudflareaccess.com/warp in a WebView so
 * the user logs in with whatever the team allows. The success page hands the team token to the official
 * app through com.cloudflare.warp://...?token=JWT; this screen catches that link instead, puts the token
 * in the vault as WARP_TEAM_TOKEN (never shown, logged or stored here), then runs `kit run private-network
 * enroll`, which registers the phone, removes the token and starts the SOCKS5 proxy.
 */
class WarpEnrollActivity : Activity() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private lateinit var status: TextView
    private lateinit var web: WebView
    private var handled = false

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val team = intent?.data?.getQueryParameter("team").orEmpty().filter { it.isLetterOrDigit() || it == '-' }
        status = TextView(this).apply {
            setPadding(32, 24, 32, 24)
            setTextColor(Color.WHITE)
            setBackgroundColor(Color.rgb(24, 24, 27))
            text = if (team.isEmpty()) "No team name: set cloudflare.team_name in Hatch first." else "Log in to $team to enroll this phone."
        }
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView, req: WebResourceRequest): Boolean = intercept(req.url)
                @Deprecated("pre-24 path")
                override fun shouldOverrideUrlLoading(view: WebView, url: String): Boolean = intercept(Uri.parse(url))
                override fun onPageFinished(view: WebView, url: String) {
                    // The success page may redirect with a meta refresh, which not every WebView routes through
                    // shouldOverrideUrlLoading for a custom scheme. Read it from the page as a fallback.
                    if (handled) return
                    view.evaluateJavascript(
                        "(function(){var m=document.querySelector(\"meta[http-equiv='refresh']\");return m?m.content:'';})()"
                    ) { raw ->
                        val content = raw?.trim('"').orEmpty()
                        val i = content.indexOf("com.cloudflare.warp://")
                        if (i >= 0) intercept(Uri.parse(content.substring(i)))
                    }
                }
            }
            layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f)
        }
        setContentView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(status)
            addView(web)
        })
        if (team.isNotEmpty()) web.loadUrl("https://$team.cloudflareaccess.com/warp")
    }

    private fun intercept(uri: Uri): Boolean {
        if (uri.scheme != "com.cloudflare.warp") return false
        val token = uri.getQueryParameter("token").orEmpty()
        if (handled || token.isEmpty()) return true
        handled = true
        web.stopLoading()
        web.loadUrl("about:blank")
        status.text = "Logged in. Enrolling this phone…"
        val kitd = getSharedPreferences("kit", Context.MODE_PRIVATE).getString("token", null)?.let { Kitd(it) }
        if (kitd == null) {
            status.text = "Hatch is not paired with the kit daemon yet: pair it, then enroll again."
            return true
        }
        scope.launch {
            val msg = runCatching {
                kitd.setSecret("WARP_TEAM_TOKEN", token)
                kitd.runCommand("private-network", "enroll")
            }.fold({ it.ifBlank { "Enrolled." } }, { "Enroll failed: ${it.message}" })
            withContext(Dispatchers.Main) {
                status.text = msg + "\n\nRun Test the private network in Hatch to check LabLAN."
            }
        }
        return true
    }

    override fun onDestroy() {
        scope.cancel()
        web.destroy()
        super.onDestroy()
    }
}
