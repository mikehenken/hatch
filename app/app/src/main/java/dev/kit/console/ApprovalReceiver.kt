package dev.kit.console

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.app.NotificationManager
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/** Approve / Deny buttons on a remote-agent request notification. Not exported: only our own PendingIntents reach it. */
class ApprovalReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        val id = intent.getStringExtra("id") ?: return
        val approve = intent.action == ACTION_APPROVE
        val token = ctx.getSharedPreferences("kit", Context.MODE_PRIVATE).getString("token", null) ?: return
        val pending = goAsync()
        CoroutineScope(Dispatchers.IO).launch {
            runCatching { Kitd(token).decide(id, approve) }
            ctx.getSystemService(NotificationManager::class.java).cancel(id.hashCode())
            pending.finish()
        }
    }

    companion object {
        const val ACTION_APPROVE = "dev.kit.console.APPROVE"
        const val ACTION_DENY = "dev.kit.console.DENY"
    }
}
