package dev.kit.console

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Keeps an eye on the kit daemon: a quiet persistent notification with live status,
 * and if the daemon stops answering, asks Termux (RUN_COMMAND) to bring it back up.
 */
class KitService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var lastWake = 0L

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(APPROVALS, "Agent requests", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "A remote MCP agent wants to change something: Approve or Deny"
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL, "Hatch status", NotificationManager.IMPORTANCE_MIN).apply {
            description = "Live status of the kit daemon"; setShowBadge(false)
        })
        val n = build("Connecting to the kit daemon…")
        if (Build.VERSION.SDK_INT >= 34) startForeground(ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        else startForeground(ID, n)
        val token = getSharedPreferences("kit", Context.MODE_PRIVATE).getString("token", null)
        if (token == null) { stopSelf(); return }
        val k = Kitd(token)
        // Remote agent requests: check every 2 s while remote access is on, every 30 s while off.
        scope.launch {
            val shown = HashSet<String>()
            while (true) {
                val on = try {
                    val (list, enabled) = k.approvals()
                    val ids = list.map { it.id }.toSet()
                    list.filter { it.id !in shown }.forEach { nm.notify(it.id.hashCode(), approvalNote(it)) }
                    (shown - ids).forEach { nm.cancel(it.hashCode()) } // answered elsewhere or expired
                    shown.clear(); shown.addAll(ids)
                    enabled
                } catch (e: KitdError) { false }
                delay(if (on) 2000 else 30_000)
            }
        }
        scope.launch {
            while (true) {
                val text = try {
                    val h = k.health()
                    val svcs = k.services()
                    "${svcs.count { it.running }} services running · ${fmtMem(h.memFree)} free"
                } catch (e: KitdError) {
                    wakeDaemon()
                    "Daemon not answering · asked Termux to restart it"
                }
                nm.notify(ID, build(text))
                delay(30_000)
            }
        }
    }

    /** Termux RUN_COMMAND (allow-external-apps=true): `sv up kitd`, at most once a minute. */
    private fun wakeDaemon() {
        val now = System.currentTimeMillis()
        if (now - lastWake < 60_000) return
        lastWake = now
        val prefix = "/data/data/com.termux/files/usr"
        val i = Intent("com.termux.RUN_COMMAND").apply {
            setClassName("com.termux", "com.termux.app.RunCommandService")
            putExtra("com.termux.RUN_COMMAND_PATH", "$prefix/bin/sh")
            putExtra("com.termux.RUN_COMMAND_ARGUMENTS", arrayOf("-c", "SVDIR=$prefix/var/service $prefix/bin/sv up kitd || $prefix/bin/kit start kitd"))
            putExtra("com.termux.RUN_COMMAND_BACKGROUND", true)
        }
        runCatching { startService(i) }
    }

    private fun approvalNote(a: Approval): Notification {
        fun action(act: String, label: String): Notification.Action {
            val i = Intent(this, ApprovalReceiver::class.java).setAction(act).putExtra("id", a.id)
            val pi = PendingIntent.getBroadcast(this, (a.id + act).hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            return Notification.Action.Builder(null, label, pi).build()
        }
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val body = a.action + if (a.detail.isNotBlank()) "\n" + a.detail.take(400) else ""
        return Notification.Builder(this, APPROVALS)
            .setSmallIcon(R.drawable.ic_stat_hatch)
            .setContentTitle("Remote agent: " + a.action.substringAfter("/v1/").substringBefore('?'))
            .setContentText(a.action)
            .setStyle(Notification.BigTextStyle().bigText(body))
            .setContentIntent(open)
            .setTimeoutAfter(maxOf(1000L, a.expires * 1000 - System.currentTimeMillis()))
            .addAction(action(ApprovalReceiver.ACTION_APPROVE, "Approve"))
            .addAction(action(ApprovalReceiver.ACTION_DENY, "Deny"))
            .build()
    }

    private fun build(text: String): Notification {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_hatch)
            .setContentTitle("Hatch")
            .setContentText(text)
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    override fun onDestroy() { scope.cancel(); super.onDestroy() }

    companion object {
        const val CHANNEL = "kit-status"
        const val APPROVALS = "kit-approvals"
        const val ID = 1
    }
}
