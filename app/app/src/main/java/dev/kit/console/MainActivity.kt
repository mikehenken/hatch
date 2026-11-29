package dev.kit.console

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.fragment.app.FragmentActivity
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.List
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

class MainActivity : FragmentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val prefs = getSharedPreferences("kit", Context.MODE_PRIVATE)
        // Pairing: `kit pair` in Termux runs `am start ... --es token <token>`.
        intent?.getStringExtra("token")?.let { prefs.edit().putString("token", it).apply() }
        val token = prefs.getString("token", null)
        // Notifications, and Termux's "Run commands" permission (opens sessions and restarts the daemon).
        val want = buildList {
            if (Build.VERSION.SDK_INT >= 33) add(Manifest.permission.POST_NOTIFICATIONS)
            add("com.termux.permission.RUN_COMMAND")
        }.filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (want.isNotEmpty()) requestPermissions(want.toTypedArray(), 1)
        if (token != null) startForegroundService(Intent(this, KitService::class.java))
        setContent { KitTheme { KitApp(token) } }
    }
}

enum class Screen(val label: String, val icon: ImageVector, val section: String) {
    Home("Home", Icons.Default.Home, "OVERVIEW"),
    Activity("Activity", Icons.AutoMirrored.Filled.List, "OVERVIEW"),
    Services("Services", Icons.Default.PlayArrow, "MANAGE"),
    Processes("Processes", Icons.Default.Build, "MANAGE"),
    Modules("Modules", Icons.Default.AddCircle, "MANAGE"),
    Config("Config", Icons.Default.Settings, "MANAGE"),
    Device("Device", Icons.Default.Phone, "DEVICE"),
    Security("Security", Icons.Default.Lock, "DEVICE"),
    Secrets("Secrets", Icons.Default.Star, "DEVICE"),
    Docs("Docs", Icons.Default.Info, "KNOWLEDGE"),
    Agents("Sessions", Icons.Default.Face, "AGENTS"),
}

/** Everything a screen needs. Live data refreshes every 2 s; screens load their own extras. */
class AppState(
    val screen: Screen,
    val onScreen: (Screen) -> Unit,
    val procs: List<Proc>,
    val android: AndroidStatus?,
    val services: List<Svc>,
    val mods: List<Mod>,
    val health: Health?,
    val error: String?,
    val tokenMissing: Boolean,
    val query: String,
    val onQuery: (String) -> Unit,
    val kitd: Kitd?,
    val scope: CoroutineScope,
    val toast: String?,
    val setToast: (String?) -> Unit,
    val refresh: () -> Unit,
    val showOnboard: Boolean = false,
    val setShowOnboard: (Boolean) -> Unit = {},
) {
    /** Run a daemon call, show its result as a toast, refresh live data. */
    fun act(label: String, block: suspend (Kitd) -> String?) {
        val k = kitd ?: return
        scope.launch {
            setToast("$label…")
            setToast(
                try { block(k)?.takeIf { it.isNotBlank() }?.lines()?.last() ?: "$label: done" }
                catch (e: KitdError) { "$label failed: ${e.message}" }
            )
            refresh()
        }
    }

    fun withScreen(onScreen: (Screen) -> Unit) = AppState(
        screen, onScreen, procs, android, services, mods, health, error, tokenMissing, query, onQuery, kitd, scope, toast, setToast, refresh,
        showOnboard, setShowOnboard,
    )

    fun opensFor(module: String) = mods.find { it.id == module }?.opens ?: emptyList()
}

@Composable
fun KitApp(token: String?) {
    var screen by remember { mutableStateOf(Screen.Home) }
    var procs by remember { mutableStateOf<List<Proc>>(emptyList()) }
    var android by remember { mutableStateOf<AndroidStatus?>(null) }
    var services by remember { mutableStateOf<List<Svc>>(emptyList()) }
    var mods by remember { mutableStateOf<List<Mod>>(emptyList()) }
    var health by remember { mutableStateOf<Health?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var query by remember { mutableStateOf("") }
    var toast by remember { mutableStateOf<String?>(null) }
    var tick by remember { mutableIntStateOf(0) }
    var showOnboard by remember { mutableStateOf(false) }
    var onboardDismissed by remember { mutableStateOf(false) }
    val kitd = remember(token) { token?.let { Kitd(it) } }
    val scope = rememberCoroutineScope()

    val currentScreen = rememberUpdatedState(screen)
    LaunchedEffect(kitd, tick) {
        if (kitd == null) return@LaunchedEffect
        while (true) {
            try {
                val wantAndroid = currentScreen.value == Screen.Processes || currentScreen.value == Screen.Agents
                val (p, a) = kitd.processesWith(wantAndroid)
                procs = p; android = a
                services = kitd.services()
                health = kitd.health()
                error = null
            } catch (e: KitdError) {
                error = e.message
            }
            delay(2000)
        }
    }
    // Modules change rarely (install, kit update); reload every 30 s so new ones show up without reopening the app.
    LaunchedEffect(kitd, tick) {
        val k = kitd ?: return@LaunchedEffect
        while (true) { runCatching { mods = k.modules() }; delay(30_000) }
    }
    LaunchedEffect(toast) {
        if (toast != null && !toast!!.endsWith("…")) { delay(5000); toast = null }
    }
    // First run only. A failed config read must not cover the app.
    LaunchedEffect(kitd) {
        val k = kitd ?: return@LaunchedEffect
        val done = try {
            k.config(null).values.any { it.key == "ui.onboarded" && it.value.trim().equals("true", ignoreCase = true) }
        } catch (_: KitdError) {
            return@LaunchedEffect
        }
        if (!done && !onboardDismissed) showOnboard = true
    }

    val state = AppState(
        screen, { screen = it; query = "" }, procs, android, services, mods, health, error, token == null, query, { query = it },
        kitd, scope, toast, { toast = it }, { tick++ }, showOnboard, { showOnboard = it },
    )

    Surface(color = K.bg, modifier = Modifier.fillMaxSize()) {
        Box(Modifier.fillMaxSize().safeDrawingPadding()) {
            BoxWithConstraints(Modifier.fillMaxSize()) {
                val wide = maxWidth >= 600.dp
                when {
                    wide && screen == Screen.Docs -> WideDocs(state)
                    wide -> TwoPane(state)
                    else -> OnePane(state)
                }
            }
            if (showOnboard && kitd != null) {
                Onboarder(kitd, scope, { toast = it }) {
                    onboardDismissed = true
                    showOnboard = false
                }
            }
        }
    }
}

/** Inner screen, Docs only: the Hatch rail stays hidden so the doc tree can use that column. */
@Composable
fun WideDocs(s: AppState) {
    Column(Modifier.fillMaxSize().padding(12.dp)) {
        s.toast?.let { Toast(it) }
        Box(Modifier.weight(1f)) { DocsScreen(s, wide = true) }
    }
}

@Composable
fun TwoPane(s: AppState) {
    Row(Modifier.fillMaxSize().padding(12.dp)) {
        Rail(s, Modifier.width(300.dp).fillMaxHeight())
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f).fillMaxHeight()) {
            Header(s.screen.label, null)
            s.toast?.let { Toast(it) }
            Box(Modifier.weight(1f)) { ScreenContent(s) }
            CommandBar(s.query, s.onQuery)
        }
    }
}

@Composable
fun OnePane(s: AppState) {
    val drawer = rememberDrawerState(DrawerValue.Closed)
    ModalNavigationDrawer(
        drawerState = drawer,
        drawerContent = {
            Rail(s.withScreen { scr -> s.onScreen(scr); s.scope.launch { drawer.close() } },
                Modifier.width(300.dp).fillMaxHeight().padding(12.dp))
        },
        scrimColor = Color.Black.copy(alpha = 0.6f),
    ) {
        Column(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
            Header(s.screen.label) { s.scope.launch { drawer.open() } }
            s.toast?.let { Toast(it) }
            Box(Modifier.weight(1f)) { ScreenContent(s) }
            CommandBar(s.query, s.onQuery)
        }
    }
}

@Composable
fun ScreenContent(s: AppState) {
    if (s.tokenMissing) {
        Notice("Not paired", "In Termux run:\n  kit pair\nThat opens this app with the daemon's token.")
        return
    }
    when (s.screen) {
        Screen.Home -> HomeScreen(s)
        Screen.Services -> ServicesScreen(s)
        Screen.Processes -> ProcessScreen(s)
        Screen.Modules -> ModulesScreen(s)
        Screen.Config -> ConfigScreen(s)
        Screen.Activity -> ActivityScreen(s)
        Screen.Docs -> DocsScreen(s)
        Screen.Device -> DeviceScreen(s)
        Screen.Security -> SecurityScreen(s)
        Screen.Secrets -> SecretsScreen(s)
        Screen.Agents -> SessionsScreen(s)
    }
}
