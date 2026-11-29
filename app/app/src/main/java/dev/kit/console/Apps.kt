package dev.kit.console

import android.app.ActivityManager
import android.app.AppOpsManager
import android.app.usage.UsageStatsManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Process
import android.provider.Settings

/** What the app can do about other apps by itself, without adb (works on mobile data too). */
object Apps {
    private val labels = HashMap<String, String?>()

    /** "com.reddit.frontpage" → "Reddit"; null when the package isn't an installed app. */
    fun label(ctx: Context, pkg: String): String? = labels.getOrPut(pkg) {
        runCatching {
            val pm = ctx.packageManager
            pm.getApplicationLabel(pm.getApplicationInfo(pkg.substringBefore(':'), 0)).toString()
        }.getOrNull()
    }

    fun openAppInfo(ctx: Context, pkg: String) {
        ctx.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:${pkg.substringBefore(':')}"))
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }

    /** Ends the app's cached background processes. Android allows this for any app (no adb needed). */
    fun killBackground(ctx: Context, pkg: String): String {
        val am = ctx.getSystemService(ActivityManager::class.java)
        am.killBackgroundProcesses(pkg.substringBefore(':'))
        return "Stopped ${label(ctx, pkg) ?: pkg} in the background (if it was there)"
    }

    fun hasUsageAccess(ctx: Context): Boolean {
        val ops = ctx.getSystemService(AppOpsManager::class.java)
        val mode = ops.unsafeCheckOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), ctx.packageName)
        return mode == AppOpsManager.MODE_ALLOWED
    }

    fun openUsageAccess(ctx: Context) {
        ctx.startActivity(Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }

    data class Recent(val pkg: String, val label: String, val lastUsed: Long, val foregroundMs: Long)

    /** Apps used in the last 6 hours, most recent first (needs Usage access). */
    fun recent(ctx: Context): List<Recent> {
        if (!hasUsageAccess(ctx)) return emptyList()
        val usm = ctx.getSystemService(UsageStatsManager::class.java)
        val now = System.currentTimeMillis()
        return usm.queryUsageStats(UsageStatsManager.INTERVAL_BEST, now - 6 * 3600_000L, now)
            .filter { it.lastTimeUsed > now - 6 * 3600_000L && it.packageName != ctx.packageName }
            .groupBy { it.packageName }
            .mapNotNull { (pkg, stats) ->
                val l = label(ctx, pkg) ?: return@mapNotNull null
                Recent(pkg, l, stats.maxOf { it.lastTimeUsed }, stats.sumOf { it.totalTimeInForeground })
            }
            .sortedByDescending { it.lastUsed }
    }
}
