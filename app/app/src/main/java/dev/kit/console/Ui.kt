package dev.kit.console

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// ---------- rail (Neech-style left panel) ----------

@Composable
fun Rail(s: AppState, modifier: Modifier) {
    Column(
        modifier.clip(RoundedCornerShape(28.dp)).background(K.panel)
            .border(1.dp, K.line, RoundedCornerShape(28.dp)).padding(horizontal = 14.dp, vertical = 20.dp)
    ) {
        Text("Hatch", color = K.text, fontSize = 26.sp, fontWeight = FontWeight.SemiBold,
            modifier = Modifier.padding(start = 10.dp, bottom = 12.dp))
        Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) {
            Screen.entries.groupBy { it.section }.forEach { (section, items) ->
                Text(section, color = K.faint, fontSize = 12.sp, letterSpacing = 1.sp,
                    modifier = Modifier.padding(start = 10.dp, top = 16.dp, bottom = 6.dp))
                items.forEach { item ->
                    val sel = item == s.screen
                    Row(
                        Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp))
                            .background(if (sel) K.surfaceHi else Color.Transparent)
                            .clickable { s.onScreen(item) }.padding(horizontal = 12.dp, vertical = 11.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(item.icon, null, tint = if (sel) K.text else K.muted, modifier = Modifier.size(20.dp))
                        Spacer(Modifier.width(14.dp))
                        Text(item.label, color = if (sel) K.text else K.muted, fontSize = 16.sp, modifier = Modifier.weight(1f))
                        if (item == Screen.Services) {
                            val n = s.services.count { it.running }
                            if (n > 0) Text("$n", color = K.faint, fontSize = 13.sp)
                        }
                    }
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 12.dp)) {
            CircleButton(Icons.Default.Settings) { s.onScreen(Screen.Config) }
            Spacer(Modifier.width(10.dp))
            Row(
                Modifier.weight(1f).height(44.dp).clip(CircleShape).background(K.surface)
                    .clickable { s.onScreen(Screen.Processes) }.padding(horizontal = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Default.Search, null, tint = K.muted, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(8.dp))
                Text("Search", color = K.muted, fontSize = 15.sp)
            }
            Spacer(Modifier.width(10.dp))
            CircleButton(Icons.Default.Add) { s.onScreen(Screen.Modules) }
        }
    }
}

@Composable
fun CircleButton(icon: ImageVector, size: Int = 44, onClick: () -> Unit) {
    Box(
        Modifier.size(size.dp).clip(CircleShape).background(K.surface).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, null, tint = K.text, modifier = Modifier.size(20.dp)) }
}

// ---------- header, toast, command bar ----------

@Composable
fun Header(title: String, onMenu: (() -> Unit)?) {
    Row(Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        if (onMenu != null) {
            CircleButton(Icons.Default.Menu, onClick = onMenu)
            Spacer(Modifier.width(12.dp))
        }
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("fold7", color = K.muted, fontSize = 14.sp)
                Icon(Icons.Default.KeyboardArrowDown, null, tint = K.faint, modifier = Modifier.size(16.dp))
            }
            Text(title, color = K.text, fontSize = 26.sp, fontWeight = FontWeight.SemiBold)
        }
        Box(Modifier.size(36.dp).clip(CircleShape).background(K.surfaceHi), contentAlignment = Alignment.Center) {
            Text("F7", color = K.text, fontSize = 12.sp, fontWeight = FontWeight.Medium)
        }
    }
}

@Composable
fun Toast(msg: String) {
    val bad = msg.contains("failed") || msg.contains("refused") || msg.contains("error", true)
    Text(msg, color = if (bad) K.bad else K.ok, fontSize = 13.sp, maxLines = 2, overflow = TextOverflow.Ellipsis,
        modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp).clip(RoundedCornerShape(12.dp))
            .background((if (bad) K.bad else K.ok).copy(alpha = 0.10f)).padding(horizontal = 12.dp, vertical = 8.dp))
}

@Composable
fun CommandBar(value: String, onChange: (String) -> Unit) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 12.dp).height(52.dp).clip(RoundedCornerShape(26.dp))
            .background(K.surface).border(1.dp, K.line, RoundedCornerShape(26.dp)).padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Default.Search, null, tint = K.muted)
        Spacer(Modifier.width(12.dp))
        Box(Modifier.weight(1f)) {
            if (value.isEmpty()) Text("Search this screen", color = K.faint, fontSize = 16.sp)
            BasicTextField(value, onChange, singleLine = true, textStyle = TextStyle(color = K.text, fontSize = 16.sp),
                cursorBrush = SolidColor(K.text), modifier = Modifier.fillMaxWidth())
        }
        if (value.isNotEmpty()) Icon(Icons.Default.Close, null, tint = K.muted,
            modifier = Modifier.size(20.dp).clickable { onChange("") })
        else Icon(Icons.AutoMirrored.Filled.Send, null, tint = K.faint, modifier = Modifier.size(20.dp))
    }
}

// ---------- small pieces ----------

@Composable
fun Notice(title: String, body: String) {
    Column(Modifier.fillMaxSize().padding(top = 24.dp)) {
        Text(title, color = K.text, fontSize = 18.sp, fontWeight = FontWeight.Medium)
        Spacer(Modifier.height(8.dp))
        Text(body, color = K.muted, fontSize = 14.sp, fontFamily = FontFamily.Monospace)
    }
}

@Composable
fun SectionLabel(text: String) {
    Text(text, color = K.faint, fontSize = 13.sp, modifier = Modifier.padding(top = 18.dp, bottom = 6.dp))
}

@Composable
fun StatusDot(kind: String) {
    when (kind) {
        "ok" -> Icon(Icons.Default.CheckCircle, null, tint = K.ok, modifier = Modifier.size(18.dp))
        "warn" -> Icon(Icons.Default.Warning, null, tint = K.warn, modifier = Modifier.size(18.dp))
        "bad" -> Icon(Icons.Default.Warning, null, tint = K.bad, modifier = Modifier.size(18.dp))
        else -> Box(Modifier.size(16.dp).border(1.5.dp, K.faint, CircleShape))
    }
}

@Composable
fun ErrorBanner(msg: String) {
    Row(
        Modifier.fillMaxWidth().padding(bottom = 8.dp).clip(RoundedCornerShape(14.dp))
            .background(K.bad.copy(alpha = 0.12f)).padding(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Default.Warning, null, tint = K.bad, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(10.dp))
        Text(msg, color = K.bad, fontSize = 14.sp)
    }
}

@Composable
fun Stat(label: String, value: String, modifier: Modifier) {
    Column(modifier.clip(RoundedCornerShape(18.dp)).background(K.surface).padding(14.dp)) {
        Text(value, color = K.text, fontSize = 20.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
        Text(label, color = K.muted, fontSize = 12.sp)
    }
}

@Composable
fun Chip(label: String, selected: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.clip(CircleShape).background(if (selected) K.surfaceHi else Color.Transparent)
            .border(1.dp, if (selected) K.surfaceHi else K.line, CircleShape)
            .clickable(onClick = onClick).padding(horizontal = 14.dp, vertical = 7.dp),
    ) { Text(label, color = if (selected) K.text else K.muted, fontSize = 13.sp) }
}

@Composable
fun ChipRow(content: @Composable RowScope.() -> Unit) {
    Row(Modifier.horizontalScroll(rememberScrollState()).padding(bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), content = content)
}

@Composable
fun ListRow(title: String, subtitle: String, kind: String? = null, trailing: String? = null, trailing2: String? = null,
            dim: Boolean = false, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).clickable(onClick = onClick)
            .padding(vertical = 10.dp, horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (kind != null) { StatusDot(kind); Spacer(Modifier.width(14.dp)) }
        Column(Modifier.weight(1f)) {
            Text(title, color = if (dim) K.muted else K.text, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (subtitle.isNotEmpty()) Text(subtitle, color = K.faint, fontSize = 13.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
        if (trailing != null) Column(horizontalAlignment = Alignment.End) {
            Text(trailing, color = K.muted, fontSize = 14.sp)
            if (trailing2 != null) Text(trailing2, color = K.faint, fontSize = 13.sp)
        } else Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = K.faint)
    }
}

@Composable
fun Mono(text: String, modifier: Modifier = Modifier) {
    Text(text, color = K.text, fontSize = 12.sp, fontFamily = FontFamily.Monospace,
        modifier = modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(K.surface).padding(12.dp))
}

@Composable
fun PrimaryButton(label: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Button(onClick, modifier.height(48.dp), shape = RoundedCornerShape(14.dp),
        colors = ButtonDefaults.buttonColors(containerColor = K.surfaceHi, contentColor = K.text)) { Text(label) }
}

@Composable
fun DangerButton(label: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    OutlinedButton(onClick, modifier.height(48.dp), shape = RoundedCornerShape(14.dp),
        border = androidx.compose.foundation.BorderStroke(1.dp, K.bad.copy(alpha = 0.5f)),
        colors = ButtonDefaults.outlinedButtonColors(contentColor = K.bad)) { Text(label) }
}

/** Sheet with Cursor-style header: title + subtitle, then content. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun KitSheet(title: String, subtitle: String, onDismiss: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = K.panel) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp).padding(bottom = 28.dp).verticalScroll(rememberScrollState())) {
            Text(title, color = K.text, fontSize = 20.sp, fontWeight = FontWeight.SemiBold)
            if (subtitle.isNotEmpty()) Text(subtitle, color = K.muted, fontSize = 13.sp, modifier = Modifier.padding(top = 4.dp, bottom = 12.dp))
            content()
        }
    }
}

// ---------- open actions ----------

/** One button per way to open a module: app, web UI, Termux session or script. */
@Composable
fun OpenButtons(s: AppState, module: String, opens: List<OpenAction>, onDone: () -> Unit = {}) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    if (opens.isEmpty()) return
    SectionLabel("Open")
    opens.forEachIndexed { i, a ->
        val icon = when (a.kind) { "app" -> "↗ app"; "url" -> "↗ web"; "termux" -> "› terminal"; else -> "↗" }
        Row(
            Modifier.fillMaxWidth().padding(vertical = 4.dp).clip(RoundedCornerShape(14.dp)).background(K.surfaceHi)
                .clickable { Opener.open(ctx, s, module, i, a)?.let { s.setToast(it) }; onDone() }
                .padding(horizontal = 16.dp, vertical = 13.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(a.label, color = K.text, fontSize = 15.sp, modifier = Modifier.weight(1f))
            Text(icon, color = K.faint, fontSize = 12.sp)
        }
    }
}

// ---------- sparkline ----------

/** Single-series line, quiet grey on the card, last value as a dot. Scale 0..max. */
@Composable
fun Sparkline(values: List<Float>, max: Float) {
    androidx.compose.foundation.Canvas(
        Modifier.fillMaxWidth().height(72.dp).clip(RoundedCornerShape(16.dp)).background(K.surface).padding(12.dp)
    ) {
        if (values.size < 2 || max <= 0f) return@Canvas
        val dx = size.width / (values.size - 1)
        val path = androidx.compose.ui.graphics.Path()
        values.forEachIndexed { i, v ->
            val x = i * dx
            val y = size.height * (1f - (v / max).coerceIn(0f, 1f))
            if (i == 0) path.moveTo(x, y) else path.lineTo(x, y)
        }
        drawPath(path, K.muted, style = androidx.compose.ui.graphics.drawscope.Stroke(width = 2.dp.toPx()))
        val last = values.last()
        drawCircle(K.text, 3.dp.toPx(), androidx.compose.ui.geometry.Offset(size.width, size.height * (1f - (last / max).coerceIn(0f, 1f))))
    }
}

// ---------- minimal native Markdown ----------

@Composable
fun Markdown(md: String) {
    var inCode = false
    val code = StringBuilder()
    val body = md.replace(Regex("^---\\n[\\s\\S]*?\\n---\\n"), "") // front matter
    Column(Modifier.fillMaxWidth()) {
        for (line in body.lines()) {
            if (line.trimStart().startsWith("```")) {
                if (inCode) { Mono(code.toString().trimEnd(), Modifier.padding(vertical = 6.dp)); code.clear() }
                inCode = !inCode
                continue
            }
            if (inCode) { code.appendLine(line); continue }
            when {
                line.startsWith("# ") -> Text(line.drop(2), color = K.text, fontSize = 24.sp, fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(top = 12.dp, bottom = 6.dp))
                line.startsWith("## ") -> Text(line.drop(3), color = K.text, fontSize = 19.sp, fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(top = 14.dp, bottom = 4.dp))
                line.startsWith("### ") -> Text(line.drop(4), color = K.text, fontSize = 16.sp, fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(top = 10.dp, bottom = 2.dp))
                line.startsWith("|") -> if (!line.contains("---")) Text(line.trim('|').split("|").joinToString("  ·  ") { it.trim() },
                    color = K.muted, fontSize = 13.sp, modifier = Modifier.padding(vertical = 2.dp))
                line.trimStart().startsWith("- ") || line.trimStart().startsWith("* ") ->
                    Text(inline("•  " + line.trimStart().drop(2)), color = K.text, fontSize = 14.sp,
                        modifier = Modifier.padding(start = (line.length - line.trimStart().length).dp * 4, top = 2.dp, bottom = 2.dp))
                line.startsWith(">") -> Text(inline(line.trimStart('>', ' ')), color = K.muted, fontSize = 14.sp,
                    modifier = Modifier.padding(vertical = 4.dp).clip(RoundedCornerShape(8.dp)).background(K.surface).padding(10.dp))
                line.isBlank() -> Spacer(Modifier.height(6.dp))
                else -> Text(inline(line), color = K.text, fontSize = 14.sp, lineHeight = 20.sp)
            }
        }
    }
}

/** **bold**, `code` and [links](x) → plain styled text. */
fun inline(s: String) = buildAnnotatedString {
    val t = s.replace(Regex("\\[([^\\]]+)\\]\\([^)]*\\)"), "$1").replace(Regex("\\[\\^[^\\]]+\\]"), "")
    var i = 0
    while (i < t.length) {
        when {
            t.startsWith("**", i) -> {
                val e = t.indexOf("**", i + 2)
                if (e > 0) { withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(t.substring(i + 2, e)) }; i = e + 2 }
                else { append(t[i]); i++ }
            }
            t[i] == '`' -> {
                val e = t.indexOf('`', i + 1)
                if (e > 0) { withStyle(SpanStyle(fontFamily = FontFamily.Monospace, background = K.surfaceHi)) { append(t.substring(i + 1, e)) }; i = e + 1 }
                else { append(t[i]); i++ }
            }
            else -> { append(t[i]); i++ }
        }
    }
}
