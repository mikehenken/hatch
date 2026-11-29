package dev.kit.console

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.mikepenz.markdown.compose.components.markdownComponents
import com.mikepenz.markdown.compose.elements.highlightedCodeBlock
import com.mikepenz.markdown.compose.elements.highlightedCodeFence
import com.mikepenz.markdown.m3.Markdown
import com.mikepenz.markdown.m3.elements.MarkdownCheckBox
import com.mikepenz.markdown.m3.markdownColor
import com.mikepenz.markdown.m3.markdownTypography

private val LINK = Color(0xFF8AB4F8)

/** Front matter (title, description, updated, tags) split from the body. */
data class FrontMatter(val fields: Map<String, String>, val body: String)

fun splitFrontMatter(md: String): FrontMatter {
    if (!md.startsWith("---\n")) return FrontMatter(emptyMap(), md)
    val end = md.indexOf("\n---", 4)
    if (end < 0) return FrontMatter(emptyMap(), md)
    val fields = md.substring(4, end).lines().mapNotNull { l ->
        val i = l.indexOf(':'); if (i <= 0) null else l.substring(0, i).trim() to l.substring(i + 1).trim().trim('"')
    }.toMap()
    return FrontMatter(fields, md.substring(end + 4).trimStart('\n'))
}

/** Resolve a link inside the hub relative to the current document. Returns a hub path or null. */
fun resolveDocLink(current: String, href: String): String? {
    val clean = href.substringBefore('#').substringBefore('?')
    if (clean.isEmpty() || !clean.endsWith(".md")) return null
    val parts = (current.substringBeforeLast('/', "").split('/') + clean.split('/')).filter { it.isNotEmpty() && it != "." }
    val out = ArrayDeque<String>()
    for (p in parts) if (p == "..") out.removeLastOrNull() else out.addLast(p)
    return out.joinToString("/")
}

/**
 * Rich native Markdown (GitHub flavour): headings, tables, task lists, block quotes, nested lists,
 * syntax-highlighted code. Hub links (relative .md) open inside the app; web links open the browser.
 */
@Composable
fun DocMarkdown(md: String, path: String, onOpenDoc: (String) -> Unit) {
    val ctx = LocalContext.current
    val fm = remember(md) { splitFrontMatter(md) }
    val body = remember(fm) {
        fm.body
            .replace(Regex("\\[\\^([^\\]]+)\\]:"), "**[$1]**") // footnote definitions → bold labels
            .replace(Regex("\\[\\^([^\\]]+)\\]"), "<sup>$1</sup>")
            .replace("<sup>", " [").replace("</sup>", "]")
            .replace(Regex("^> \\[!(NOTE|WARNING|TIP|IMPORTANT|CAUTION)\\]\\s*$", RegexOption.MULTILINE)) { "> **${it.groupValues[1].lowercase().replaceFirstChar { c -> c.uppercase() }}**" }
    }
    val handler = remember(path) {
        object : UriHandler {
            override fun openUri(uri: String) {
                val doc = resolveDocLink(path, uri)
                when {
                    doc != null -> onOpenDoc(doc)
                    uri.startsWith("http") || uri.startsWith("mailto:") ->
                        runCatching { ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(uri)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                    else -> Unit // anchors and non-Markdown files: nothing to open
                }
            }
        }
    }
    val base = TextStyle(color = K.text, fontSize = 15.sp, lineHeight = 23.sp)
    Column(Modifier.fillMaxWidth()) {
        fm.fields["title"]?.let { Text(it, color = K.text, fontSize = 26.sp, fontWeight = FontWeight.SemiBold, lineHeight = 32.sp) }
        fm.fields["description"]?.let { Text(it, color = K.muted, fontSize = 14.sp, lineHeight = 20.sp, modifier = Modifier.padding(top = 4.dp)) }
        val meta = listOfNotNull(fm.fields["updated"]?.let { "updated $it" }, fm.fields["tags"]?.trim('[', ']')?.takeIf { it.isNotBlank() })
        if (meta.isNotEmpty()) Text(meta.joinToString(" · "), color = K.faint, fontSize = 12.sp, modifier = Modifier.padding(top = 6.dp, bottom = 8.dp))
        CompositionLocalProvider(LocalUriHandler provides handler) {
            Markdown(
                content = body,
                modifier = Modifier.fillMaxWidth(),
                colors = markdownColor(
                    text = K.text, codeText = K.text, inlineCodeText = Color(0xFFE6C07B), linkText = LINK,
                    codeBackground = K.surface, inlineCodeBackground = K.surfaceHi, dividerColor = K.line,
                    tableText = K.text, tableBackground = K.panel,
                ),
                typography = markdownTypography(
                    h1 = base.copy(fontSize = 24.sp, lineHeight = 30.sp, fontWeight = FontWeight.SemiBold),
                    h2 = base.copy(fontSize = 20.sp, lineHeight = 27.sp, fontWeight = FontWeight.SemiBold),
                    h3 = base.copy(fontSize = 17.sp, lineHeight = 24.sp, fontWeight = FontWeight.SemiBold),
                    h4 = base.copy(fontSize = 16.sp, fontWeight = FontWeight.SemiBold),
                    h5 = base.copy(fontWeight = FontWeight.SemiBold),
                    h6 = base.copy(color = K.muted, fontWeight = FontWeight.SemiBold),
                    text = base, paragraph = base, ordered = base, bullet = base, list = base,
                    code = TextStyle(color = K.text, fontSize = 13.sp, lineHeight = 19.sp, fontFamily = FontFamily.Monospace),
                    inlineCode = base.copy(fontFamily = FontFamily.Monospace, fontSize = 14.sp),
                    quote = base.copy(color = K.muted).plus(SpanStyle(fontStyle = FontStyle.Italic)),
                    link = base.copy(color = LINK, textDecoration = TextDecoration.Underline),
                    table = base.copy(fontSize = 13.sp, lineHeight = 19.sp),
                ),
                components = markdownComponents(
                    codeBlock = highlightedCodeBlock,
                    codeFence = highlightedCodeFence,
                    checkbox = { MarkdownCheckBox(it.content, it.node, it.typography.text) },
                ),
            )
        }
    }
}

/** A search hit inside the hub: document, line number and the matching line. */
@Composable
fun SearchHit(title: String, path: String, line: String) {
    Column(Modifier.fillMaxWidth().padding(vertical = 6.dp).clip(RoundedCornerShape(12.dp)).background(K.surface).padding(12.dp)) {
        Text(title, color = K.text, fontSize = 14.sp, fontWeight = FontWeight.Medium)
        Text(path, color = K.faint, fontSize = 11.sp, fontFamily = FontFamily.Monospace)
        Text(line, color = K.muted, fontSize = 13.sp, modifier = Modifier.padding(top = 4.dp), maxLines = 3)
    }
}
