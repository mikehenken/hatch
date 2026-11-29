package dev.kit.console

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

/** Palette taken from the Cursor mobile and Neech references: near-black, quiet greys, colour only for status. */
object K {
    val bg = Color(0xFF0A0A0A)
    val panel = Color(0xFF111111)
    val surface = Color(0xFF1A1A1A)
    val surfaceHi = Color(0xFF242424)
    val line = Color(0xFF232323)
    val text = Color(0xFFEDEDED)
    val muted = Color(0xFF9A9A9A)
    val faint = Color(0xFF5E5E5E)
    val ok = Color(0xFF6FCF97)
    val warn = Color(0xFFF2B54A)
    val bad = Color(0xFFF2766B)
    val accent = Color(0xFF8A4B2D) // warm brown used for the user's own actions
}

@Composable
fun KitTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = darkColorScheme(
            background = K.bg,
            surface = K.surface,
            surfaceVariant = K.surfaceHi,
            surfaceContainerLow = K.panel,
            surfaceContainer = K.surface,
            surfaceContainerHigh = K.surfaceHi,
            primary = K.text,
            onPrimary = K.bg,
            onBackground = K.text,
            onSurface = K.text,
            onSurfaceVariant = K.muted,
            outline = K.line,
            error = K.bad,
        ),
        content = content,
    )
}
