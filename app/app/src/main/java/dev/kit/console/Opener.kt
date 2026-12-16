package dev.kit.console

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri

/**
 * Opens what a module provides: a web UI in the browser, an Android app (or its Play Store page),
 * a command in a new Termux session, or the module's own open script through the daemon.
 * Returns a message for the toast, or null when the daemon call is still running.
 */
object Opener {
    private const val PREFIX = "/data/data/com.termux/files/usr"

    fun open(ctx: Context, s: AppState, module: String, index: Int, a: OpenAction): String? = when (a.kind) {
        "url" -> start(ctx, Intent(Intent.ACTION_VIEW, Uri.parse(a.target)), "Opened ${a.target}")
        "app" -> {
            val launch = ctx.packageManager.getLaunchIntentForPackage(a.target)
            when {
                launch != null -> start(ctx, launch, "Opened ${a.label.removePrefix("Open ")}")
                a.store.isNotEmpty() -> start(ctx, Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=${a.store}")),
                    "Not installed: opening Play Store")
                else -> "${a.target} is not installed"
            }
        }
        "termux" -> termux(ctx, a.target, a.label)
        "script" -> {
            s.act(a.label) { k ->
                val h = k.openScript(module, index)
                if (h.copy.isNotEmpty()) copySensitive(ctx, h.copy)
                if (h.openUrl.startsWith("hatch://warp-enroll")) {
                    // In-app screen (not exported): explicit intent only.
                    start(ctx, Intent(ctx, WarpEnrollActivity::class.java).setData(Uri.parse(h.openUrl)), "")
                } else if (h.openUrl.isNotEmpty()) start(ctx, Intent(Intent.ACTION_VIEW, Uri.parse(h.openUrl)), "")
                if (h.openApp.isNotEmpty()) ctx.packageManager.getLaunchIntentForPackage(h.openApp)?.let { start(ctx, it, "") }
                h.message
            }
            null
        }
        else -> "Unknown open kind ${a.kind}"
    }

    /** Runs a command in a new foreground Termux session (needs allow-external-apps and the RUN_COMMAND permission). */
    fun termux(ctx: Context, command: String, label: String): String {
        val i = Intent("com.termux.RUN_COMMAND").apply {
            setClassName("com.termux", "com.termux.app.RunCommandService")
            putExtra("com.termux.RUN_COMMAND_PATH", "$PREFIX/bin/bash")
            putExtra("com.termux.RUN_COMMAND_ARGUMENTS", arrayOf("-lc", command))
            putExtra("com.termux.RUN_COMMAND_WORKDIR", "/data/data/com.termux/files/home")
            putExtra("com.termux.RUN_COMMAND_BACKGROUND", false)
            putExtra("com.termux.RUN_COMMAND_SESSION_ACTION", "0") // open the new session in Termux
        }
        return try {
            ctx.startService(i)
            ctx.packageManager.getLaunchIntentForPackage("com.termux")?.let { start(ctx, it, "") }
            "Opened in Termux: $label"
        } catch (e: SecurityException) {
            "Termux refused: allow Kit under Termux's \"Run commands\" permission (App info > Permissions)"
        } catch (e: Exception) {
            "Could not reach Termux: ${e.message}"
        }
    }

    /** Copy a secret: marked sensitive (hidden from clipboard previews), cleared after 2 minutes if still ours. */
    fun copySensitive(ctx: Context, text: String, label: String = "Kit pairing link") {
        val cm = ctx.getSystemService(android.content.ClipboardManager::class.java) ?: return
        val stamp = "$label ${System.nanoTime()}"
        val clip = android.content.ClipData.newPlainText(stamp, text)
        clip.description.extras = android.os.PersistableBundle().apply {
            putBoolean(android.content.ClipDescription.EXTRA_IS_SENSITIVE, true)
            putBoolean("android.content.extra.IS_SENSITIVE", true)
        }
        cm.setPrimaryClip(clip)
        android.os.Handler(android.os.Looper.getMainLooper()).postDelayed({
            runCatching {
                if (cm.primaryClip?.description?.label == stamp) {
                    if (android.os.Build.VERSION.SDK_INT >= 28) cm.clearPrimaryClip()
                    else cm.setPrimaryClip(android.content.ClipData.newPlainText("", ""))
                }
            }
        }, 120_000)
    }

    private fun start(ctx: Context, i: Intent, ok: String): String = try {
        ctx.startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); ok
    } catch (e: ActivityNotFoundException) {
        "Nothing on this phone can open that"
    }
}
