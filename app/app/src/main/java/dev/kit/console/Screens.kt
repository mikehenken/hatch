package dev.kit.console

import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import androidx.compose.runtime.mutableIntStateOf
import kotlinx.coroutines.delay
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

private val HEAVY_MODULES = setOf("gpu-image", "comfyui", "cursor-desktop")
private const val HEAVY_BYTES = 1_500L * 1048576

fun matches(q: String, vararg fields: String) = q.isBlank() || fields.any { it.contains(q.trim(), ignoreCase = true) }

/** Vault names keep only uppercase letters, digits, and underscores. */
fun vaultSecretName(raw: String): String = raw.uppercase().filter { it.isLetterOrDigit() || it == '_' }

/** Load something once per screen visit (and again when `key` changes). */
@Composable
fun <T> load(s: AppState, key: Any? = Unit, block: suspend (Kitd) -> T): Pair<T?, String?> {
    var data by remember { mutableStateOf<T?>(null) }
    var err by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(s.kitd, key, s.toast) {
        val k = s.kitd ?: return@LaunchedEffect
        try { data = block(k); err = null } catch (e: KitdError) { err = e.message }
    }
    return data to err
}

// ---------------- Home ----------------

@Composable
fun HomeScreen(s: AppState) {
    val heavy = s.services.filter { it.running && it.rss > HEAVY_BYTES }
    val freeGb = s.health?.let { it.memFree / 1073741824.0 } ?: 0.0
    val (mods, _) = load(s) { it.modules() }
    val (exposure, _) = load(s) { it.exposure() }
    val exposed = exposure?.filter { it.exposed } ?: emptyList()
    LazyColumn(Modifier.fillMaxSize()) {
        item {
            s.error?.let { ErrorBanner(it) }
            Row(Modifier.fillMaxWidth()) {
                Stat("Memory free", s.health?.let { fmtMem(it.memFree) } ?: "–", Modifier.weight(1f))
                Spacer(Modifier.width(10.dp))
                Stat("Services running", "${s.services.count { it.running }}/${s.services.size}", Modifier.weight(1f))
                Spacer(Modifier.width(10.dp))
                Stat("Modules", "${mods?.count { it.installed } ?: "–"}", Modifier.weight(1f))
            }
        }
        item {
            val (pts, _) = load(s) { it.metrics(6) }
            if (!pts.isNullOrEmpty() && pts.size > 1) {
                SectionLabel("Free memory, last 6 hours")
                Sparkline(pts.map { it.second.toFloat() }, s.health?.memTotal?.toFloat() ?: pts.maxOf { it.second }.toFloat())
            }
        }
        val attention = heavy.isNotEmpty() || exposed.isNotEmpty() || (s.health != null && freeGb < 1.0)
        if (attention) item { SectionLabel("Need attention") }
        items(heavy) { svc ->
            ListRow(svc.title, "using ${fmtMem(svc.rss)} · tap to manage", "warn") { s.onScreen(Screen.Services) }
        }
        if (s.health != null && freeGb < 1.0) item {
            ListRow("Memory is low", "%.1f GB free · stop heavy services".format(freeGb), "warn") { s.onScreen(Screen.Processes) }
        }
        items(exposed) { l ->
            ListRow("${l.owner} reachable on your network", "${l.addr}:${l.port} · see Security", "warn") { s.onScreen(Screen.Security) }
        }
        item { SectionLabel("Running") }
        items(s.services.filter { it.running && it !in heavy }) { svc ->
            ListRow(svc.title, listOfNotNull(svc.port?.let { "port $it" }, fmtMem(svc.rss)).joinToString(" · "), "ok") {
                s.onScreen(Screen.Services)
            }
        }
        item {
            SectionLabel("Quick actions")
            Row(Modifier.fillMaxWidth()) {
                PrimaryButton("Free RAM", Modifier.weight(1f)) {
                    s.act("Free RAM") { k ->
                        val stopped = s.services.filter { it.running && it.module in HEAVY_MODULES }
                        stopped.forEach { k.serviceAction(it.module, "stop") }
                        if (stopped.isEmpty()) "Nothing heavy running" else "Stopped " + stopped.joinToString { it.title }
                    }
                }
                Spacer(Modifier.width(10.dp))
                PrimaryButton("Run doctor", Modifier.weight(1f)) {
                    s.act("Doctor") { k ->
                        val ids = (mods ?: k.modules()).filter { it.installed }.map { it.id }
                        val failed = ids.filter { runCatching { k.moduleAction(it, "doctor") }.isFailure }
                        if (failed.isEmpty()) "Doctor: ${ids.size}/${ids.size} ok" else "Doctor failed: " + failed.joinToString()
                    }
                }
            }
        }
    }
}

// ---------------- Services ----------------

@Composable
fun ServicesScreen(s: AppState) {
    var sel by remember { mutableStateOf<Svc?>(null) }
    val list = s.services.filter { matches(s.query, it.title, it.module, it.category) }
    LazyColumn(Modifier.fillMaxSize()) {
        item { s.error?.let { ErrorBanner(it) } }
        item { SectionLabel("Running") }
        items(list.filter { it.running }) { svc ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) {
                    ListRow(svc.title, listOfNotNull(svc.port?.let { "port $it" }, fmtMem(svc.rss), "%.1f%% CPU".format(svc.cpu)).joinToString(" · "),
                        if (svc.rss > HEAVY_BYTES) "warn" else "ok") { sel = svc }
                }
                QuickOpen(s, svc.module)
            }
        }
        item { SectionLabel("Stopped") }
        items(list.filter { !it.running }) { svc ->
            ListRow(svc.title, listOfNotNull(svc.port?.let { "port $it" }, svc.category).joinToString(" · "), "off", dim = true) { sel = svc }
        }
        val others = s.mods.filter { m -> m.installed && m.opens.isNotEmpty() && s.services.none { it.module == m.id } }
            .filter { matches(s.query, it.name, it.id, it.category) }
        if (others.isNotEmpty()) item { SectionLabel("Apps and tools (no background service)") }
        items(others) { m ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) { ListRow(m.name, m.summary, null, dim = false) { s.onScreen(Screen.Modules) } }
                QuickOpen(s, m.id)
            }
        }
    }
    sel?.let { svc0 ->
        val svc = s.services.find { it.module == svc0.module && it.name == svc0.name } ?: svc0
        KitSheet(svc.title, "module ${svc.module} · ${svc.category}" + (svc.port?.let { " · port $it" } ?: ""), { sel = null }) {
            if (svc.running) Mono("running · pids ${svc.pids.joinToString()} · ${fmtMem(svc.rss)} · %.1f%% CPU".format(svc.cpu))
            else Mono("stopped")
            Spacer(Modifier.height(14.dp))
            if (!svc.canStart) Text("This module has no start/stop scripts.", color = K.muted, fontSize = 13.sp)
            else if (svc.running) {
                PrimaryButton("Restart", Modifier.fillMaxWidth()) { s.act("Restart ${svc.title}") { it.serviceAction(svc.module, "restart") }; sel = null }
                Spacer(Modifier.height(8.dp))
                DangerButton("Stop", Modifier.fillMaxWidth()) { s.act("Stop ${svc.title}") { it.serviceAction(svc.module, "stop") }; sel = null }
            } else {
                PrimaryButton("Start", Modifier.fillMaxWidth()) { s.act("Start ${svc.title}") { it.serviceAction(svc.module, "start") }; sel = null }
            }
            OpenButtons(s, svc.module, s.opensFor(svc.module)) { sel = null }
            Spacer(Modifier.height(8.dp))
            Text("Settings for this module →", color = K.muted, fontSize = 14.sp,
                modifier = Modifier.padding(top = 8.dp).clickable { sel = null; s.onScreen(Screen.Config) })
        }
    }
}

// ---------------- Processes ----------------

enum class SortBy(val label: String) { Memory("Memory"), Cpu("CPU"), Name("Name"), Pid("PID"), Age("Age") }

@Composable
fun ProcessScreen(s: AppState) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var sort by remember { mutableStateOf(SortBy.Memory) }
    var side by remember { mutableStateOf("all") }
    var sel by remember { mutableStateOf<Proc?>(null) }
    var connecting by remember { mutableStateOf(false) }
    fun title(p: Proc) = if (p.side == "android" && p.pkg.isNotEmpty()) Apps.label(ctx, p.pkg)?.let { l ->
        if (p.name.contains(':')) "$l (${p.name.substringAfter(':')})" else l } ?: p.display else p.display
    val list = s.procs
        .filter { side == "all" || it.side == side }
        .filter { matches(s.query, title(it), it.cmd, it.module, it.pkg, it.pid.toString()) }
        .let { l ->
            when (sort) {
                SortBy.Memory -> l.sortedByDescending { it.rss }
                SortBy.Cpu -> l.sortedByDescending { it.cpu }
                SortBy.Name -> l.sortedBy { title(it).lowercase() }
                SortBy.Pid -> l.sortedBy { it.pid }
                SortBy.Age -> l.sortedBy { it.uptime }
            }
        }
    val a = s.android
    val androidUp = a?.connected == true
    Column(Modifier.fillMaxSize()) {
        s.error?.let { ErrorBanner(it) }
        ChipRow {
            SortBy.entries.forEach { Chip(it.label, sort == it) { sort = it } }
            Box(Modifier.width(1.dp).height(20.dp).background(K.line))
            listOf("all", "termux", "guest", "android").forEach { sd -> Chip(sd.replaceFirstChar { it.uppercase() }, side == sd) { side = sd } }
        }
        if (!androidUp && (side == "all" || side == "android")) {
            Column(Modifier.fillMaxWidth().padding(vertical = 6.dp).clip(RoundedCornerShape(14.dp)).background(K.surface).padding(14.dp)) {
                Text("Other apps and system processes", color = K.text, fontSize = 15.sp, fontWeight = FontWeight.Medium)
                Text("Android hides them from apps. Hatch reads them over wireless debugging, which Android only runs on Wi-Fi." +
                    (a?.error?.takeIf { it.isNotBlank() }?.let { "\n$it" } ?: ""), color = K.muted, fontSize = 13.sp, lineHeight = 18.sp)
                Spacer(Modifier.height(10.dp))
                PrimaryButton(if (connecting) "Connecting…" else "Connect wireless debugging", Modifier.fillMaxWidth()) {
                    val k = s.kitd ?: return@PrimaryButton
                    connecting = true
                    s.scope.launch {
                        val (ok, msg) = try { k.androidConnect() } catch (e: KitdError) { false to (e.message ?: "failed") }
                        connecting = false; s.setToast(msg); if (ok) s.refresh()
                    }
                }
            }
        }
        Text("${list.size} of ${s.procs.size} · ${fmtMem(list.sumOf { it.rss })} · " +
            (if (androidUp) "all processes on the phone" else "Termux and Ubuntu only") + " · refreshes every 2 s",
            color = K.faint, fontSize = 12.sp, modifier = Modifier.padding(top = 4.dp, bottom = 4.dp))
        LazyColumn(Modifier.fillMaxSize()) {
            if (!androidUp && side == "android") item { RecentAppsFallback(s) }
            items(list, key = { it.side + it.pid }) { p ->
                val sub = when (p.side) {
                    "android" -> listOf(p.pid.toString(), if (p.kind == "app") "app" else "system", p.user).joinToString(" · ")
                    else -> listOf(p.pid.toString(), p.side, fmtAge(p.uptime), p.module).filter { it.isNotEmpty() }.joinToString(" · ")
                }
                ListRow(title(p), sub, trailing = fmtMem(p.rss), trailing2 = "%.1f%%".format(p.cpu), dim = p.side == "android" && p.kind != "app") { sel = p }
                HorizontalDivider(color = K.line, thickness = 0.5.dp)
            }
        }
    }
    sel?.let { p ->
        if (p.side == "android") { AndroidProcSheet(s, p, title(p)) { sel = null }; return@let }
        var confirm by remember(p.pid) { mutableStateOf(!p.protected) }
        KitSheet(p.display, "PID ${p.pid} · ${p.side} · up ${fmtAge(p.uptime)} · ${fmtMem(p.rss)} · %.1f%% CPU".format(p.cpu)
            + (if (p.module.isNotEmpty()) " · ${p.module}" else ""), { sel = null }) {
            Mono(p.cmd)
            if (p.protected) Text("Protected: stopping it may break the kit or your session.", color = K.warn, fontSize = 13.sp,
                modifier = Modifier.padding(top = 10.dp))
            Spacer(Modifier.height(16.dp))
            fun go(sig: String, tree: Boolean) {
                s.act("$sig ${p.display}") { it.kill(p.pid, sig, force = p.protected, tree = tree); "Sent $sig to ${p.display} (${p.pid})" }
                sel = null
            }
            if (!confirm) PrimaryButton("I understand, show stop options", Modifier.fillMaxWidth()) { confirm = true }
            else {
                if (p.module.isNotEmpty()) {
                    PrimaryButton("Stop service (${p.module})", Modifier.fillMaxWidth()) {
                        s.act("Stop ${p.module}") { it.serviceAction(p.module, "stop") }; sel = null
                    }
                    Spacer(Modifier.height(8.dp))
                }
                PrimaryButton("Stop (TERM)", Modifier.fillMaxWidth()) { go("TERM", false) }
                Spacer(Modifier.height(8.dp))
                PrimaryButton("Stop with children", Modifier.fillMaxWidth()) { go("TERM", true) }
                Spacer(Modifier.height(8.dp))
                DangerButton("Force kill (KILL)", Modifier.fillMaxWidth()) { go("KILL", false) }
            }
        }
    }
}

/** Actions for another app's or the system's process (read over wireless debugging). */
@Composable
fun AndroidProcSheet(s: AppState, p: Proc, title: String, onClose: () -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    val sub = "PID ${p.pid} · ${if (p.kind == "app") "app" else "system"} · ${p.user} · ${fmtMem(p.rss)} · %.1f%% CPU".format(p.cpu)
    KitSheet(title, sub, onClose) {
        if (p.pkg.isNotEmpty()) Text(p.pkg, color = K.faint, fontSize = 12.sp, fontFamily = FontFamily.Monospace)
        Mono(p.cmd, Modifier.padding(top = 8.dp))
        Spacer(Modifier.height(14.dp))
        when {
            p.kind != "app" -> Text("System process. Android does not let apps stop system processes without root.",
                color = K.muted, fontSize = 13.sp)
            p.protected -> {
                Text("Protected: stopping ${title} would break the phone, Termux or Hatch.", color = K.warn, fontSize = 13.sp)
                Spacer(Modifier.height(10.dp))
                PrimaryButton("App info", Modifier.fillMaxWidth()) { Apps.openAppInfo(ctx, p.pkg); onClose() }
            }
            else -> {
                PrimaryButton("Kill if in background", Modifier.fillMaxWidth()) {
                    s.act("Kill $title") { it.appAction(p.pkg, "kill") }; onClose()
                }
                Spacer(Modifier.height(8.dp))
                DangerButton("Force stop $title", Modifier.fillMaxWidth()) {
                    s.act("Force stop $title") { it.appAction(p.pkg, "stop") }; onClose()
                }
                Spacer(Modifier.height(8.dp))
                PrimaryButton("App info", Modifier.fillMaxWidth()) { Apps.openAppInfo(ctx, p.pkg); onClose() }
                Text("Force stop ends every process of the app, like the button in App info. Kill only ends it if it is not on screen.",
                    color = K.faint, fontSize = 12.sp, modifier = Modifier.padding(top = 8.dp))
            }
        }
    }
}

/** Without wireless debugging: recently used apps (Usage access) with stop-in-background and App info. */
@Composable
fun RecentAppsFallback(s: AppState) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var tick by remember { mutableIntStateOf(0) }
    val access = remember(tick) { Apps.hasUsageAccess(ctx) }
    val recent = remember(tick, access) { if (access) Apps.recent(ctx) else emptyList() }
    LaunchedEffect(Unit) { while (true) { delay(5000); tick++ } }
    SectionLabel("Recent apps (no wireless debugging needed)")
    if (!access) {
        Text("Allow Usage access for Hatch to list the apps you used recently.", color = K.muted, fontSize = 13.sp)
        Spacer(Modifier.height(8.dp))
        PrimaryButton("Open Usage access settings", Modifier.fillMaxWidth()) { Apps.openUsageAccess(ctx) }
        return
    }
    if (recent.isEmpty()) Text("No apps used in the last 6 hours.", color = K.faint, fontSize = 13.sp)
    recent.forEach { r ->
        Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(r.label, color = K.text, fontSize = 15.sp)
                Text("used ${fmtAge((System.currentTimeMillis() - r.lastUsed) / 1000)} ago · ${r.pkg}", color = K.faint, fontSize = 12.sp, maxLines = 1)
            }
            if (!(r.pkg in setOf("com.termux", "dev.kit.console"))) Chip("Stop in background", false) { s.setToast(Apps.killBackground(ctx, r.pkg)) }
            Spacer(Modifier.width(6.dp))
            Chip("App info", false) { Apps.openAppInfo(ctx, r.pkg) }
        }
    }
    HorizontalDivider(color = K.line, thickness = 0.5.dp, modifier = Modifier.padding(vertical = 8.dp))
}

// ---------------- Modules ----------------

@Composable
fun ModulesScreen(s: AppState) {
    val (mods, err) = load(s) { it.modules() }
    var sel by remember { mutableStateOf<Mod?>(null) }
    var adopt by remember { mutableStateOf(false) }
    var filter by remember { mutableStateOf("all") }
    val list = (mods ?: emptyList())
        .filter { filter == "all" || (filter == "installed" && it.installed) || (filter == "available" && !it.installed) }
        .filter { matches(s.query, it.name, it.id, it.category, it.summary, *it.provides.toTypedArray()) }
    Column(Modifier.fillMaxSize()) {
        err?.let { ErrorBanner(it) }
        ChipRow { listOf("all", "installed", "available").forEach { f -> Chip(f.replaceFirstChar { it.uppercase() }, filter == f) { filter = f } } }
        ListRow("Register a tool", "A program already on this phone") { adopt = true }
        LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
            list.groupBy { it.category }.toSortedMap().forEach { (cat, ms) ->
                item { SectionLabel(cat.replace('-', ' ').replaceFirstChar { it.uppercase() }) }
                items(ms) { m ->
                    val kind = when { m.installed -> "ok"; m.blockers.isNotEmpty() -> "bad"; else -> "off" }
                    ListRow(m.name, m.summary, kind, dim = !m.installed) { sel = m }
                }
            }
        }
    }
    sel?.let { selMod ->
        // Re-derive from the live list so install/remove/doctor state updates in place after refresh().
        val m = (mods ?: emptyList()).find { it.id == selMod.id } ?: selMod
        var output by remember(m.id) { mutableStateOf<String?>(null) }
        KitSheet(m.name, "${m.id} ${m.version} · ${m.category} · ${m.side} · ${m.source}", { sel = null }) {
            Text(m.summary, color = K.text, fontSize = 14.sp)
            if (m.provides.isNotEmpty()) { SectionLabel("Provides"); Text(m.provides.joinToString("\n"), color = K.muted, fontSize = 13.sp, fontFamily = FontFamily.Monospace) }
            if (m.consumes.isNotEmpty()) { SectionLabel("Works with"); Text(m.consumes.joinToString("\n"), color = K.muted, fontSize = 13.sp, fontFamily = FontFamily.Monospace) }
            SectionLabel("Risk")
            Text("network: ${m.network.ifEmpty { "not declared" }}" + (if (m.privileges.isNotEmpty()) "\nprivileges: " + m.privileges.joinToString() else ""),
                color = K.muted, fontSize = 13.sp)
            if (m.blockers.isNotEmpty()) { SectionLabel("Can't install yet"); m.blockers.forEach { Text("• $it", color = K.bad, fontSize = 13.sp) } }
            output?.let { Spacer(Modifier.height(10.dp)); Mono(it) }
            Spacer(Modifier.height(16.dp))
            val scope = s.scope
            fun run(action: String) {
                val k = s.kitd ?: return
                output = "$action…"
                scope.launch {
                    output = try { k.moduleAction(m.id, action).ifBlank { "$action: ok" } } catch (e: KitdError) { "$action failed: ${e.message}" }
                    s.refresh()
                }
            }
            val kitCmds = m.commands.filter { it.kind == "kit" && it.name.isNotBlank() }
            if (kitCmds.isNotEmpty()) {
                SectionLabel("Commands")
                kitCmds.forEach { c ->
                    if (c.summary.isNotBlank()) Text(c.summary, color = K.muted, fontSize = 13.sp, modifier = Modifier.padding(bottom = 4.dp))
                    PrimaryButton(c.name, Modifier.fillMaxWidth()) {
                        val k = s.kitd ?: return@PrimaryButton
                        output = "${c.name}…"
                        scope.launch {
                            output = try { k.runCommand(m.id, c.name).ifBlank { "${c.name}: ok" } }
                                catch (e: KitdError) { "${c.name} failed: ${e.message}" }
                            s.refresh()
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                }
            }
            if (m.installed) OpenButtons(s, m.id, m.opens) { sel = null }
            if (m.installed) {
                Spacer(Modifier.height(12.dp))
                PrimaryButton("Run doctor", Modifier.fillMaxWidth()) { run("doctor") }
                Spacer(Modifier.height(8.dp))
                DangerButton("Remove", Modifier.fillMaxWidth()) { run("remove") }
            } else if (m.blockers.isEmpty()) {
                PrimaryButton("Install", Modifier.fillMaxWidth()) { run("install") }
            }
        }
    }
    if (adopt) AdoptSheet(s) { adopt = false }
}

@Composable
fun AdoptSheet(s: AppState, onDismiss: () -> Unit) {
    var name by remember { mutableStateOf("") }
    var kind by remember { mutableStateOf("") }
    var bin by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val kinds = listOf("database" to "database", "agent" to "agent CLI", "service" to "service")
    KitSheet("Register a tool", "A program already on this phone. Kit does not download it.", onDismiss) {
        Field("Name", name) { name = it; error = null }
        Spacer(Modifier.height(10.dp))
        Text("Kind", color = K.faint, fontSize = 12.sp)
        Spacer(Modifier.height(4.dp))
        ChipRow {
            kinds.forEach { (value, label) -> Chip(label, kind == value) { kind = value; error = null } }
        }
        Spacer(Modifier.height(10.dp))
        Field("Binary name", bin) { bin = it; error = null }
        error?.let { Text(it, color = K.bad, fontSize = 13.sp, modifier = Modifier.padding(top = 10.dp)) }
        Spacer(Modifier.height(16.dp))
        PrimaryButton(if (busy) "Registering…" else "Register", Modifier.fillMaxWidth()) {
            if (busy) return@PrimaryButton
            when {
                name.isBlank() -> { error = "Name is required"; return@PrimaryButton }
                kind.isBlank() -> { error = "Choose a kind"; return@PrimaryButton }
                bin.isBlank() -> { error = "Binary name is required"; return@PrimaryButton }
            }
            val k = s.kitd ?: return@PrimaryButton
            busy = true
            error = null
            s.scope.launch {
                try {
                    k.adopt(name.trim(), kind, bin.trim())
                    s.setToast("Registered. Install it from the list.")
                    s.refresh()
                    onDismiss()
                } catch (e: KitdError) {
                    error = e.message
                    busy = false
                }
            }
        }
    }
}

// ---------------- Config ----------------

@Composable
fun ConfigScreen(s: AppState) {
    val (mods, _) = load(s) { it.modules() }
    var feature by remember { mutableStateOf<String?>(null) }
    val (cfg, err) = load(s, feature) { it.config(feature) }
    var edit by remember { mutableStateOf<CfgVal?>(null) }
    var adding by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxSize()) {
        err?.let { ErrorBanner(it) }
        ChipRow {
            Chip("Main", feature == null) { feature = null }
            mods?.filter { it.installed }?.forEach { m -> Chip(m.id, feature == m.id) { feature = m.id } }
        }
        cfg?.let { c ->
            Text(c.file.replace("/data/data/com.termux/files/home", "~"), color = K.faint, fontSize = 12.sp, fontFamily = FontFamily.Monospace,
                modifier = Modifier.padding(vertical = 4.dp))
            c.errors.forEach { Text("⚠ $it", color = K.warn, fontSize = 12.sp) }
            LazyColumn(Modifier.fillMaxSize()) {
                items(c.values.filter { matches(s.query, it.key, it.value, it.layer, c.schema[it.key]?.help ?: "") }) { v ->
                    val e = c.schema[v.key]
                    val locked = c.locked.any { v.key == it || v.key.startsWith("$it.") }
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).clickable { edit = v }.padding(vertical = 10.dp, horizontal = 4.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(prettyKey(v.key), color = K.text, fontSize = 15.sp)
                            Text(e?.help?.takeIf { it.isNotBlank() } ?: v.key, color = K.faint, fontSize = 12.sp, maxLines = 2, lineHeight = 16.sp)
                            Text("from: ${v.layer}", color = K.faint, fontSize = 11.sp)
                        }
                        if (locked) Icon(Icons.Default.Lock, null, tint = K.faint, modifier = Modifier.size(14.dp).padding(end = 4.dp))
                        ValuePill(v.value, e)
                    }
                    HorizontalDivider(color = K.line, thickness = 0.5.dp)
                }
                item {
                    Text("+ Add a setting", color = K.muted, fontSize = 14.sp,
                        modifier = Modifier.padding(vertical = 14.dp).clickable { adding = true })
                }
            }
        }
    }
    val c = cfg
    if (adding && c != null) {
        val unset = c.schema.keys.filter { k -> c.values.none { it.key == k } }.sorted()
        KitSheet("Add a setting", "Known settings for " + (feature ?: "the main config") + " that are not set yet", { adding = false }) {
            if (unset.isEmpty()) Text("Every known setting already has a value. Add a custom one below.", color = K.muted, fontSize = 13.sp)
            unset.forEach { k ->
                val e = c.schema[k]!!
                Column(Modifier.fillMaxWidth().padding(vertical = 4.dp).clip(RoundedCornerShape(12.dp)).background(K.surface)
                    .clickable { adding = false; edit = CfgVal(k, "", "new", "") }.padding(12.dp)) {
                    Text(prettyKey(k), color = K.text, fontSize = 15.sp)
                    Text(e.help, color = K.faint, fontSize = 12.sp, lineHeight = 16.sp)
                }
            }
            Spacer(Modifier.height(8.dp))
            PrimaryButton("Custom setting (env.NAME, extra.anything)", Modifier.fillMaxWidth()) { adding = false; edit = CfgVal("", "", "new", "") }
        }
    }
    edit?.let { v -> SettingEditor(s, v, c?.schema?.get(v.key), feature, c?.locked ?: emptyList()) { edit = null } }
}

/** "logging.retention_days" → "Logging · Retention days" */
fun prettyKey(k: String): String = k.split('.').joinToString(" · ") { part ->
    part.replace('_', ' ').replaceFirstChar { it.uppercase() } }

@Composable
fun ValuePill(value: String, e: SchemaEntry?) {
    val shown = when {
        e?.type == "bool" -> if (value == "true") "On" else "Off"
        value.length > 22 -> value.take(20) + "…"
        else -> value
    }
    Box(Modifier.clip(androidx.compose.foundation.shape.CircleShape).background(K.surfaceHi).padding(horizontal = 12.dp, vertical = 6.dp)) {
        Text(shown, color = K.text, fontSize = 13.sp, maxLines = 1)
    }
}

/** Editor chosen by the setting's type: picker, switch, number with range, list or text with help. */
@Composable
fun SettingEditor(s: AppState, v: CfgVal, e: SchemaEntry?, feature: String?, locked: List<String>, onClose: () -> Unit) {
    var key by remember(v) { mutableStateOf(v.key) }
    var value by remember(v) { mutableStateOf(v.value.trim('[', ']').replace("\"", "")) }
    val isLocked = feature != null && locked.any { key == it || key.startsWith("$it.") }
    var error by remember(v) { mutableStateOf<String?>(null) }
    val hasService = feature != null && s.services.any { it.module == feature }
    var restartAfter by remember(v) { mutableStateOf(e?.restart == true && hasService) }
    val scope = rememberCoroutineScope()
    /** Save; show the daemon's validation error in the sheet; optionally restart the module's service. */
    fun save(newValue: String) {
        val k = s.kitd ?: return
        scope.launch {
            try {
                k.setConfig(key, newValue, feature)
                var msg = "Saved ${prettyKey(key)} = $newValue"
                if (restartAfter && feature != null) {
                    k.serviceAction(feature, "restart"); msg += " · restarted $feature"
                } else if (e?.restart == true) msg += " (restart the service to apply)"
                s.setToast(msg); s.refresh(); onClose()
            } catch (x: KitdError) { error = x.message }
        }
    }
    val where = "writes to " + (feature?.let { "features/$it.toml" } ?: "kit.toml") + if (v.layer != "new") " · now from: ${v.layer}" else ""
    KitSheet(if (key.isEmpty()) "New setting" else prettyKey(key), where, onClose) {
        if (key.isEmpty()) {
            Field("key, for example env.MY_VAR or extra.note", key) { key = it }
            Spacer(Modifier.height(8.dp))
        }
        e?.help?.takeIf { it.isNotBlank() }?.let { Text(it, color = K.muted, fontSize = 14.sp, lineHeight = 20.sp, modifier = Modifier.padding(bottom = 12.dp)) }
        if (isLocked) {
            Text("Locked by security.locked: change it in the main config.", color = K.warn, fontSize = 13.sp)
            return@KitSheet
        }
        when (e?.type) {
            "choice" -> if (e.options.isEmpty()) {
                Text("No choices found on this phone.", color = K.warn, fontSize = 13.sp)
            } else e.options.forEach { o ->
                val sel = o == value
                Row(Modifier.fillMaxWidth().padding(vertical = 4.dp).clip(RoundedCornerShape(14.dp))
                    .background(if (sel) K.surfaceHi else K.surface).clickable { save(o) }.padding(14.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(18.dp).clip(androidx.compose.foundation.shape.CircleShape)
                        .background(if (sel) K.text else androidx.compose.ui.graphics.Color.Transparent)
                        .then(Modifier.padding(2.dp)))
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(o, color = K.text, fontSize = 15.sp)
                        e.optionHelp[o]?.let { Text(it, color = K.faint, fontSize = 12.sp, lineHeight = 16.sp) }
                    }
                    if (sel) Text("current", color = K.faint, fontSize = 12.sp)
                }
            }
            "bool" -> Row(Modifier.fillMaxWidth()) {
                listOf("true" to "On", "false" to "Off").forEach { (raw, label) ->
                    val sel = value == raw
                    Box(Modifier.weight(1f).padding(4.dp).clip(RoundedCornerShape(14.dp))
                        .background(if (sel) K.surfaceHi else K.surface).clickable { save(raw) }.padding(vertical = 16.dp),
                        contentAlignment = Alignment.Center) { Text(label + if (sel) "  ✓" else "", color = K.text, fontSize = 15.sp) }
                }
            }
            else -> {
                val hint = when (e?.type) {
                    "int" -> "whole number" + rangeText(e)
                    "number" -> "number" + rangeText(e)
                    "list" -> "comma-separated, for example: security.bind, network.allow_lan"
                    "path" -> "folder path, for example /home/termux/code"
                    null -> "free text; numbers, true/false and [lists] are stored as such"
                    else -> "text"
                }
                Field(hint, value, numeric = e?.type == "int" || e?.type == "number") { value = it }
                Spacer(Modifier.height(12.dp))
                PrimaryButton("Save", Modifier.fillMaxWidth()) { if (key.isNotBlank()) save(value) }
            }
        }
        error?.let { Text(it, color = K.bad, fontSize = 13.sp, modifier = Modifier.padding(top = 10.dp)) }
        if (e?.restart == true) {
            if (hasService) Row(Modifier.fillMaxWidth().padding(top = 10.dp).clickable { restartAfter = !restartAfter },
                verticalAlignment = Alignment.CenterVertically) {
                androidx.compose.material3.Switch(checked = restartAfter, onCheckedChange = { restartAfter = it })
                Spacer(Modifier.width(10.dp))
                Text("Restart $feature after saving so it takes effect", color = K.muted, fontSize = 13.sp)
            } else Text("Takes effect after the service restarts.", color = K.faint, fontSize = 12.sp, modifier = Modifier.padding(top = 10.dp))
        }
        Text("Files stay the source of truth: the app edits the same TOML and keeps your comments.",
            color = K.faint, fontSize = 12.sp, modifier = Modifier.padding(top = 6.dp))
    }
}

fun rangeText(e: SchemaEntry): String = when {
    e.min != null && e.max != null -> ", ${fmtNum(e.min)} to ${fmtNum(e.max)}"
    e.min != null -> ", at least ${fmtNum(e.min)}"
    e.max != null -> ", at most ${fmtNum(e.max)}"
    else -> ""
}
fun fmtNum(d: Double) = if (d == Math.floor(d)) d.toLong().toString() else d.toString()

@Composable
fun Field(label: String, value: String, numeric: Boolean = false, password: Boolean = false, onChange: (String) -> Unit) {
    Column {
        Text(label, color = K.faint, fontSize = 12.sp)
        BasicTextField(value, onChange, singleLine = true,
            textStyle = TextStyle(color = K.text, fontSize = 15.sp, fontFamily = FontFamily.Monospace),
            cursorBrush = SolidColor(K.text),
            visualTransformation = if (password) androidx.compose.ui.text.input.PasswordVisualTransformation() else androidx.compose.ui.text.input.VisualTransformation.None,
            keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(
                keyboardType = when {
                    password -> androidx.compose.ui.text.input.KeyboardType.Password
                    numeric -> androidx.compose.ui.text.input.KeyboardType.Decimal
                    else -> androidx.compose.ui.text.input.KeyboardType.Text
                }),
            modifier = Modifier.fillMaxWidth().padding(top = 4.dp).clip(RoundedCornerShape(12.dp)).background(K.surface).padding(12.dp))
    }
}

// ---------------- Activity ----------------

@Composable
fun ActivityScreen(s: AppState) {
    val (entries, err) = load(s) { it.journal(200) }
    val fmt = remember { SimpleDateFormat("MMM d HH:mm:ss", Locale.getDefault()) }
    LazyColumn(Modifier.fillMaxSize()) {
        item { err?.let { ErrorBanner(it) } }
        items((entries ?: emptyList()).filter { matches(s.query, it.action, it.target, it.who, it.detail) }) { e ->
            ListRow("${e.action}  ${e.target}", listOf(e.who, e.detail).filter { it.isNotEmpty() }.joinToString(" · "),
                if (e.ok) "ok" else "bad", trailing = fmt.format(Date((e.t * 1000).toLong()))) {}
            HorizontalDivider(color = K.line, thickness = 0.5.dp)
        }
    }
}

// ---------------- Docs ----------------

data class Hit(val path: String, val title: String, val line: Int, val text: String)

@Composable
fun DocsScreen(s: AppState, wide: Boolean = false) {
    val (docs, err) = load(s) { it.docs() }
    var stack by remember { mutableStateOf(listOf<String>()) }
    var showNew by remember { mutableStateOf(false) }
    var wideQuery by remember { mutableStateOf("") }
    val current = stack.lastOrNull()
    val (md, mdErr) = load(s, current) { k -> current?.let { k.doc(it) } }
    val q = if (wide) wideQuery.trim() else s.query.trim()
    val minChars = if (wide) 2 else 3
    val (hits, _) = load(s, Triple(q, wide, current == null)) { k ->
        if (q.length >= minChars && (wide || current == null)) k.searchDocs(q) else emptyList()
    }
    val filtered = (docs ?: emptyList()).filter { matches(q, it.title, it.path) }
    val scroll = rememberScrollState()
    val ctx = LocalContext.current
    LaunchedEffect(current) { scroll.scrollTo(0) }
    fun openDoc(path: String) { stack = listOf(path) }
    fun exportCurrent() {
        val path = current ?: return
        val k = s.kitd ?: return
        val title = docs?.find { it.path == path }?.title ?: path
        val loaded = md
        s.scope.launch {
            val exp = try {
                k.exportDoc(path)
            } catch (e: KitdError) {
                if (!loaded.isNullOrBlank()) runCatching { shareMarkdown(ctx, title, loaded) }
                s.setToast("Export failed: ${e.message}")
                return@launch
            }
            val raw = loaded?.takeIf { it.isNotBlank() } ?: exp.markdown
            if (raw.isBlank()) {
                s.setToast(if (exp.saved.isBlank()) "Export failed: empty document" else "Saved ${exp.saved}")
                return@launch
            }
            try {
                shareMarkdown(ctx, title, raw)
            } catch (e: Exception) {
                s.setToast(if (exp.saved.isBlank()) "Export failed: ${e.message}" else "Saved ${exp.saved}")
                return@launch
            }
            s.setToast(if (exp.saved.isBlank()) "Exported" else "Saved ${exp.saved}")
        }
    }
    if (wide) {
        Row(Modifier.fillMaxSize()) {
            Column(Modifier.width(300.dp).fillMaxHeight()) {
                Row(
                    Modifier.fillMaxWidth().clickable { s.onScreen(Screen.Home) }.padding(bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.AutoMirrored.Filled.ArrowBack, null, tint = K.muted, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("Back to Hatch", color = K.muted, fontSize = 14.sp)
                }
                DocQueryField(wideQuery) { wideQuery = it }
                ListRow("New", "Title and group") { showNew = true }
                err?.let { ErrorBanner(it) }
                LazyColumn(Modifier.weight(1f).fillMaxWidth()) { docTree(filtered, q, hits, minChars) { openDoc(it) } }
            }
            Spacer(Modifier.width(16.dp))
            Column(Modifier.weight(1f).fillMaxHeight()) {
                if (current == null) {
                    Text("Choose a document", color = K.muted, fontSize = 14.sp, modifier = Modifier.padding(top = 8.dp))
                } else {
                    PrimaryButton("Export Markdown", Modifier.fillMaxWidth()) { exportCurrent() }
                    Spacer(Modifier.height(8.dp))
                    if (stack.size > 1) {
                        Row(Modifier.clickable { stack = stack.dropLast(1) }.padding(bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.AutoMirrored.Filled.ArrowBack, null, tint = K.muted, modifier = Modifier.size(18.dp))
                            Spacer(Modifier.width(6.dp))
                            Text(stack[stack.size - 2], color = K.muted, fontSize = 13.sp, fontFamily = FontFamily.Monospace, maxLines = 1)
                        }
                    }
                    mdErr?.let { ErrorBanner(it) }
                    Column(Modifier.weight(1f).verticalScroll(scroll)) {
                        md?.let { DocMarkdown(it, current) { path -> stack = stack + path } }
                        Spacer(Modifier.height(24.dp))
                        Text(current, color = K.faint, fontSize = 11.sp, fontFamily = FontFamily.Monospace)
                    }
                }
            }
        }
    } else if (current != null) {
        Column(Modifier.fillMaxSize()) {
            Row(Modifier.clickable { stack = stack.dropLast(1) }.padding(bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, null, tint = K.muted, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(6.dp))
                Text(if (stack.size > 1) stack[stack.size - 2] else "All documents", color = K.muted, fontSize = 13.sp, fontFamily = FontFamily.Monospace, modifier = Modifier.weight(1f))
            }
            PrimaryButton("Export Markdown", Modifier.fillMaxWidth()) { exportCurrent() }
            Spacer(Modifier.height(8.dp))
            mdErr?.let { ErrorBanner(it) }
            Column(Modifier.weight(1f).verticalScroll(scroll)) {
                md?.let { DocMarkdown(it, current) { path -> stack = stack + path } }
                Spacer(Modifier.height(24.dp))
                Text(current, color = K.faint, fontSize = 11.sp, fontFamily = FontFamily.Monospace)
            }
        }
    } else {
        LazyColumn(Modifier.fillMaxSize()) {
            item { err?.let { ErrorBanner(it) } }
            item { ListRow("New", "Title and group") { showNew = true } }
            docTree(filtered, q, hits, minChars) { openDoc(it) }
        }
    }
    if (showNew) NewDocSheet(s, onCreated = { stack = listOf(it); showNew = false }) { showNew = false }
}

@Composable
private fun DocQueryField(value: String, onChange: (String) -> Unit) {
    Row(
        Modifier.fillMaxWidth().padding(bottom = 8.dp).height(44.dp).clip(RoundedCornerShape(22.dp))
            .background(K.surface).padding(horizontal = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Default.Search, null, tint = K.muted, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(8.dp))
        Box(Modifier.weight(1f)) {
            if (value.isEmpty()) Text("Search documents", color = K.faint, fontSize = 15.sp)
            BasicTextField(value, onChange, singleLine = true, textStyle = TextStyle(color = K.text, fontSize = 15.sp),
                cursorBrush = SolidColor(K.text), modifier = Modifier.fillMaxWidth())
        }
        if (value.isNotEmpty()) Icon(Icons.Default.Close, null, tint = K.muted,
            modifier = Modifier.size(18.dp).clickable { onChange("") })
    }
}

private fun LazyListScope.docTree(docs: List<Doc>, query: String, hits: List<Hit>?, minChars: Int, onOpen: (String) -> Unit) {
    if (query.length >= minChars) {
        item { SectionLabel("In the text (${hits?.size ?: 0})") }
        items(hits ?: emptyList()) { h ->
            Box(Modifier.clickable { onOpen(h.path) }) { SearchHit(h.title, "${h.path}:${h.line}", h.text) }
        }
        item { SectionLabel("Titles") }
    }
    docs.groupBy { it.group }.forEach { (group, ds) ->
        item { SectionLabel(if (group.isEmpty()) "Docs" else group.replaceFirstChar { it.uppercase() }) }
        items(ds) { d -> ListRow(d.title, d.path) { onOpen(d.path) } }
    }
}

@Composable
fun NewDocSheet(s: AppState, onCreated: (String) -> Unit, onDismiss: () -> Unit) {
    var title by remember { mutableStateOf("") }
    var group by remember { mutableStateOf("notes") }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    KitSheet("New document", "Adds a Markdown note to the hub", onDismiss) {
        Field("Title", title) { title = it; error = null }
        Spacer(Modifier.height(10.dp))
        Field("Group", group) { group = it; error = null }
        error?.let { Text(it, color = K.bad, fontSize = 13.sp, modifier = Modifier.padding(top = 10.dp)) }
        Spacer(Modifier.height(16.dp))
        PrimaryButton(if (busy) "Creating…" else "Create", Modifier.fillMaxWidth()) {
            if (busy) return@PrimaryButton
            if (title.isBlank()) { error = "Title is required"; return@PrimaryButton }
            val k = s.kitd ?: return@PrimaryButton
            busy = true
            s.scope.launch {
                try {
                    val path = k.createDoc(title.trim(), group.trim().ifBlank { "notes" })
                    if (path.isBlank()) {
                        error = "Create failed"
                        busy = false
                    } else {
                        s.setToast("Created")
                        s.refresh()
                        onCreated(path)
                    }
                } catch (e: KitdError) {
                    error = e.message
                    busy = false
                }
            }
        }
    }
}

private fun shareMarkdown(ctx: android.content.Context, title: String, markdown: String) {
    val send = Intent(Intent.ACTION_SEND).apply {
        type = "text/markdown"
        putExtra(Intent.EXTRA_TEXT, markdown)
        if (title.isNotBlank()) putExtra(Intent.EXTRA_SUBJECT, title)
    }
    ctx.startActivity(Intent.createChooser(send, "Export Markdown"))
}

// ---------------- Device ----------------

@Composable
fun DeviceScreen(s: AppState) {
    val (facts, err) = load(s) { it.facts() }
    LazyColumn(Modifier.fillMaxSize()) {
        item {
            ListRow("Set up this phone", "Pairing, security, docs, tools, Cloudflare") { s.setShowOnboard(true) }
            err?.let { ErrorBanner(it) }
            s.health?.let {
                Row(Modifier.fillMaxWidth()) {
                    Stat("Memory free", fmtMem(it.memFree), Modifier.weight(1f))
                    Spacer(Modifier.width(10.dp))
                    Stat("Memory total", fmtMem(it.memTotal), Modifier.weight(1f))
                }
            }
            SectionLabel("Facts (from kit probe; re-checked when the daemon starts)")
        }
        items((facts ?: emptyList()).filter { matches(s.query, it.first, it.second) }) { (k, v) ->
            Row(Modifier.fillMaxWidth().padding(vertical = 8.dp, horizontal = 4.dp)) {
                Text(k, color = K.muted, fontSize = 14.sp, modifier = Modifier.weight(0.4f))
                Text(v, color = K.text, fontSize = 14.sp, modifier = Modifier.weight(0.6f), maxLines = 2)
            }
            HorizontalDivider(color = K.line, thickness = 0.5.dp)
        }
    }
}

// ---------------- Security ----------------

@Composable
fun SecurityScreen(s: AppState) {
    val (ls, err) = load(s) { it.exposure() }
    val (cfg, _) = load(s) { it.config(null) }
    var confirm by remember { mutableStateOf(false) }
    LazyColumn(Modifier.fillMaxSize()) {
        item {
            err?.let { ErrorBanner(it) }
            val exposed = ls?.filter { it.exposed } ?: emptyList()
            Text(if (exposed.isEmpty()) "Nothing the kit knows about is reachable from your network."
                 else "${exposed.size} thing(s) reachable from your network", color = if (exposed.isEmpty()) K.ok else K.warn,
                fontSize = 16.sp, fontWeight = FontWeight.Medium, modifier = Modifier.padding(vertical = 6.dp))
            SectionLabel("Listening ports (probed on loopback and your Wi-Fi address)")
        }
        items(ls ?: emptyList()) { l ->
            ListRow("${l.owner} :${l.port}", if (l.exposed) "reachable at ${l.addr} from other devices" else "this phone only (127.0.0.1)",
                if (l.exposed) "warn" else "ok", trailing = if (l.exposed) "exposed" else "local") {}
        }
        item { RemoteAccessSection(s) }
        item { SectionLabel("Security settings") }
        items(cfg?.values?.filter { it.key.startsWith("security.") || it.key.startsWith("network.") || it.key.startsWith("agents.") } ?: emptyList()) { v ->
            ListRow(v.key, "from: ${v.layer}", trailing = v.value) { s.onScreen(Screen.Config) }
        }
        item {
            SectionLabel("Lockdown")
            Text("Stops every service except the kit daemon. SSH stays up so the guest bridge keeps working.",
                color = K.muted, fontSize = 13.sp, modifier = Modifier.padding(bottom = 10.dp))
            if (!confirm) DangerButton("Lockdown…", Modifier.fillMaxWidth()) { confirm = true }
            else DangerButton("Confirm lockdown", Modifier.fillMaxWidth()) {
                confirm = false
                s.act("Lockdown") { k -> val st = k.lockdown(false); if (st.isEmpty()) "Lockdown: nothing to stop" else "Stopped " + st.joinToString() }
            }
            Spacer(Modifier.height(20.dp))
        }
    }
}

/** Remote MCP kill switch, security level, and pending approvals. */
@Composable
fun RemoteAccessSection(s: AppState) {
    var state by remember { mutableStateOf<RemoteState?>(null) }
    LaunchedEffect(s.kitd) {
        val k = s.kitd ?: return@LaunchedEffect
        while (true) { runCatching { state = k.remoteState() }; kotlinx.coroutines.delay(2000) }
    }
    val on = state?.enabled == true
    val level = state?.securityLevel ?: "ask"
    val levels = listOf("read", "ask", "allow", "run-everything")
    val levelHelp = mapOf(
        "read" to "Reads only; no shell",
        "ask" to "Approve every non-read (including shell)",
        "allow" to "Kit + shell; no approvals",
        "run-everything" to "Same as allow; no approvals",
    )
    SectionLabel("Remote access")
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
        Column(Modifier.weight(1f)) {
            Text(if (on) "On: cloud agents can use Remote MCP" else "Off: Remote MCP is refused", color = if (on) K.warn else K.ok, fontSize = 15.sp)
            Text("Needs Cloudflare Tunnel + Access. Muse is one client. Level: $level — ${levelHelp[level]}", color = K.muted, fontSize = 12.sp)
        }
        androidx.compose.material3.Switch(checked = on, onCheckedChange = { v ->
            s.act(if (v) "Remote access on" else "Remote access off") { k -> k.setConfig("security.remote_mcp", v.toString(), null); state = k.remoteState(); null }
        })
    }
    Text("Security level", color = K.muted, fontSize = 12.sp, modifier = Modifier.padding(top = 8.dp, bottom = 4.dp))
    levels.forEach { lv ->
        val selected = level == lv
        fun setLevel() {
            s.act("Level $lv") { k ->
                // Must write the remote-mcp feature file; main alone is overridden by features/remote-mcp.toml
                k.setConfig("remote.security_level", lv, "remote-mcp")
                state = k.remoteState()
                null
            }
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.fillMaxWidth().clickable { setLevel() }.padding(vertical = 6.dp)
        ) {
            androidx.compose.material3.RadioButton(selected = selected, onClick = { setLevel() })
            Column(Modifier.padding(start = 8.dp)) {
                Text(lv, color = K.text, fontSize = 14.sp, fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal)
                Text(levelHelp[lv] ?: "", color = K.muted, fontSize = 12.sp)
            }
        }
    }
    if (level == "ask") {
        state?.approvals?.forEach { a ->
            Column(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
                Text(a.action, color = K.text, fontSize = 14.sp)
                if (a.detail.isNotBlank()) Mono(a.detail.take(300))
                Row(Modifier.padding(top = 6.dp)) {
                    PrimaryButton("Approve", Modifier.weight(1f)) { s.act("Approved") { k -> k.decide(a.id, true); state = k.remoteState(); null } }
                    Spacer(Modifier.width(8.dp))
                    DangerButton("Deny", Modifier.weight(1f)) { s.act("Denied") { k -> k.decide(a.id, false); state = k.remoteState(); null } }
                }
            }
        }
    }
}

/** On-device vault: list / set / replace / clear. View requires device passcode or biometrics. */
@Composable
fun SecretsScreen(s: AppState) {
    val activity = androidx.compose.ui.platform.LocalContext.current as? androidx.fragment.app.FragmentActivity
    var tick by remember { mutableIntStateOf(0) }
    val (rows, err) = load(s, tick) { it.secrets() }
    var editName by remember { mutableStateOf<String?>(null) } // null = closed; "" = new; else replace
    var nameField by remember { mutableStateOf("") }
    var valueField by remember { mutableStateOf("") }
    var confirmClear by remember { mutableStateOf<String?>(null) }
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var revealed by remember { mutableStateOf<Pair<String, String>?>(null) } // name to value
    LaunchedEffect(revealed?.first) {
        val name = revealed?.first ?: return@LaunchedEffect
        delay(60_000)
        if (revealed?.first == name) revealed = null
    }
    LazyColumn(Modifier.fillMaxSize()) {
        item {
            err?.let { ErrorBanner(it) }
            Text("Vault secrets on this phone. Viewing a value asks for your device passcode or biometrics. Copy is available while it is showing, and the value hides again after 60 seconds.",
                color = K.muted, fontSize = 13.sp, modifier = Modifier.padding(bottom = 10.dp))
            PrimaryButton("Add secret…", Modifier.fillMaxWidth()) {
                editName = ""; nameField = ""; valueField = ""
            }
            Spacer(Modifier.height(8.dp))
        }
        revealed?.let { (name, value) ->
            item {
                SectionLabel("Showing $name")
                Mono(value)
                Row(Modifier.padding(top = 8.dp, bottom = 12.dp)) {
                    PrimaryButton("Copy", Modifier.weight(1f)) {
                        Opener.copySensitive(ctx, value, "Kit secret")
                        s.setToast("Copied")
                    }
                    Spacer(Modifier.width(8.dp))
                    DangerButton("Hide", Modifier.weight(1f)) { revealed = null }
                }
            }
        }
        if (editName != null) {
            item {
                SectionLabel(if (editName == "") "New secret" else "Replace $editName")
                if (editName == "") {
                    BasicTextField(
                        value = nameField,
                        onValueChange = { nameField = vaultSecretName(it) },
                        textStyle = TextStyle(color = K.text, fontSize = 14.sp, fontFamily = FontFamily.Monospace),
                        cursorBrush = SolidColor(K.accent),
                        modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
                        decorationBox = { inner ->
                            Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(K.surface).padding(12.dp)) {
                                if (nameField.isEmpty()) Text("NAME_IN_CAPS", color = K.faint, fontSize = 14.sp)
                                inner()
                            }
                        }
                    )
                }
                BasicTextField(
                    value = valueField,
                    onValueChange = { valueField = it },
                    textStyle = TextStyle(color = K.text, fontSize = 14.sp, fontFamily = FontFamily.Monospace),
                    cursorBrush = SolidColor(K.accent),
                    modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp),
                    decorationBox = { inner ->
                        Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(K.surface).padding(12.dp)) {
                            if (valueField.isEmpty()) Text("value (hidden after save)", color = K.faint, fontSize = 14.sp)
                            inner()
                        }
                    }
                )
                Row(Modifier.padding(top = 8.dp)) {
                    PrimaryButton("Save", Modifier.weight(1f)) {
                        val name = if (editName == "") nameField.trim() else editName!!
                        if (name.isBlank() || valueField.isEmpty()) return@PrimaryButton
                        val v = valueField
                        s.act("Saved $name") { k -> k.setSecret(name, v); editName = null; valueField = ""; tick++; null }
                    }
                    Spacer(Modifier.width(8.dp))
                    DangerButton("Cancel", Modifier.weight(1f)) { editName = null; valueField = "" }
                }
                Spacer(Modifier.height(12.dp))
            }
        }
        items(rows ?: emptyList(), key = { it.name }) { row ->
            Column(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
                ListRow(row.name, row.purpose.ifBlank { "—" }, if (row.set) "ok" else "warn",
                    trailing = if (row.set) "set" else "unset") {}
                Row(Modifier.padding(top = 4.dp)) {
                    if (row.set) {
                        PrimaryButton("View", Modifier.weight(1f)) {
                            val act = activity
                            if (act == null) {
                                s.setToast("Unlock unavailable")
                                return@PrimaryButton
                            }
                            unlockDevice(act, "Reveal secret", row.name,
                                onOk = {
                                    s.scope.launch {
                                        try {
                                            val v = s.kitd?.revealSecret(row.name) ?: return@launch
                                            revealed = row.name to v
                                        } catch (e: KitdError) {
                                            s.setToast("Reveal failed: ${e.message}")
                                        }
                                    }
                                },
                                onFail = { s.setToast(it) })
                        }
                        Spacer(Modifier.width(8.dp))
                    }
                    PrimaryButton("Replace", Modifier.weight(1f)) { editName = row.name; valueField = "" }
                    Spacer(Modifier.width(8.dp))
                    if (confirmClear == row.name) {
                        DangerButton("Confirm clear", Modifier.weight(1f)) {
                            s.act("Cleared ${row.name}") { k -> k.unsetSecret(row.name); confirmClear = null; tick++; null }
                        }
                    } else {
                        DangerButton("Clear", Modifier.weight(1f)) { confirmClear = row.name }
                    }
                }
            }
        }
        if (rows != null && rows.isEmpty()) {
            item { Text("No secrets in the vault yet.", color = K.faint, fontSize = 14.sp) }
        }
    }
}

// ---------------- Sessions (agents) ----------------

private val AGENTS = listOf("claude", "opencode", "codex", "gemini", "cursor-agent", "agent", "aider", "copilot", "agy", "muse")

@Composable
fun SessionsScreen(s: AppState) {
    val sessions = s.procs.filter { p ->
        val bin = p.cmd.substringBefore(' ').substringAfterLast('/')
        AGENTS.any { bin == it } || bin.startsWith("muse-bin") || (p.name.matches(Regex("[0-9.]+")) && p.cmd.contains("claude"))
    }.filter { matches(s.query, it.display, it.cmd) }
    LazyColumn(Modifier.fillMaxSize()) {
        item {
            Text("Agent CLIs running on this phone. Approvals from agents arrive as notifications (phase 3).",
                color = K.muted, fontSize = 13.sp, modifier = Modifier.padding(bottom = 8.dp))
        }
        if (sessions.isEmpty()) item { Text("No agent sessions running.", color = K.faint, fontSize = 14.sp) }
        items(sessions, key = { it.pid }) { p ->
            ListRow(p.cmd.substringBefore(' ').substringAfterLast('/').let { if (it.matches(Regex("[0-9.]+"))) "claude" else if (it.startsWith("muse-bin")) "muse" else it },
                "${p.pid} · ${p.side} · up ${fmtAge(p.uptime)}", "ok", trailing = fmtMem(p.rss), trailing2 = "%.1f%%".format(p.cpu)) {
                s.onScreen(Screen.Processes); s.onQuery(p.pid.toString())
            }
        }
    }
}



/** Small pill on a row that runs the module's first open action (usually its app or web UI). */
@Composable
fun QuickOpen(s: AppState, module: String) {
    val opens = s.opensFor(module)
    val first = opens.firstOrNull { it.kind == "app" || it.kind == "url" || it.kind == "script" } ?: opens.firstOrNull() ?: return
    val ctx = androidx.compose.ui.platform.LocalContext.current
    Box(
        Modifier.padding(start = 8.dp).clip(androidx.compose.foundation.shape.CircleShape).background(K.surfaceHi)
            .clickable { Opener.open(ctx, s, module, opens.indexOf(first), first)?.let { s.setToast(it) } }
            .padding(horizontal = 14.dp, vertical = 8.dp),
    ) { Text("Open", color = K.text, fontSize = 13.sp) }
}
