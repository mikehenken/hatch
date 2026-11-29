package dev.kit.console

import android.content.Context
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/** Quick-settings tile: stop the heavy services (GPU server, ComfyUI, Cursor) in one tap. */
class FreeRamTile : TileService() {
    private val heavy = setOf("gpu-image", "comfyui", "cursor-desktop")

    private fun kitd(): Kitd? = getSharedPreferences("kit", Context.MODE_PRIVATE).getString("token", null)?.let { Kitd(it) }

    override fun onStartListening() {
        val k = kitd() ?: return
        CoroutineScope(Dispatchers.IO).launch {
            val running = runCatching { k.services().filter { it.running && it.module in heavy } }.getOrNull()
            qsTile?.apply {
                state = if (running.isNullOrEmpty()) Tile.STATE_INACTIVE else Tile.STATE_ACTIVE
                subtitle = when {
                    running == null -> "kit offline"
                    running.isEmpty() -> "nothing heavy"
                    else -> "${running.size} heavy · " + fmtMem(running.sumOf { it.rss })
                }
                updateTile()
            }
        }
    }

    override fun onClick() {
        val k = kitd() ?: return
        CoroutineScope(Dispatchers.IO).launch {
            runCatching {
                k.services().filter { it.running && it.module in heavy }.forEach { k.serviceAction(it.module, "stop") }
            }
            onStartListening()
        }
    }
}
