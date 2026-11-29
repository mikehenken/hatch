package dev.kit.console

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/**
 * A 12 GB Fold 7 reports about 10.8 GB to Linux. When the profile SKU is 12, say 12 GB Fold 7
 * and do not show the smaller visible number.
 */
fun phoneRamLine(skuRamGb: Double, visibleGb: String?): String {
    if (skuRamGb == 12.0) return "This phone is a 12 GB Fold 7."
    val shown = visibleGb?.trim().orEmpty()
    if (shown.isEmpty() || shown == "null") return ""
    return "$shown GB"
}

private enum class SetupStep(
    val title: String,
    val purpose: String,
    val after: String,
    val more: String,
    val optional: Boolean,
) {
    Pair(
        "Pair",
        "The daemon is on this phone.",
        "kit pair connects Hatch.",
        "In Termux, kit pair opens this app and hands it the daemon token. Hatch then talks only to 127.0.0.1:8765.",
        false,
    ),
    Phone(
        "This phone",
        "Hatch reads this phone so modules know what fits.",
        "Device keeps the same facts whenever you want them.",
        "",
        false,
    ),
    Security(
        "Security",
        "The daemon binds to localhost.",
        "You can leave read, ask, and allow as they are.",
        "Setup does not change the level. You can change it later on Security.",
        false,
    ),
    Docs(
        "Docs",
        "Docs keeps notes on this phone.",
        "You can add a note and export it as Markdown.",
        "New asks for a title and a group. Export shares the Markdown, and writes a copy only when you tap it.",
        false,
    ),
    Tools(
        "Tools",
        "This step is optional.",
        "You can register a program already on the phone.",
        "Kinds are database, agent CLI, and service. You name the binary. Kit does not download the program. If it is missing, the error says it is not on this phone.",
        true,
    ),
    Cloudflare(
        "Cloudflare",
        "Cloudflare is optional.",
        "You can save an account, a zone, and a team name, and keep the token in the vault.",
        "Skip does not save the account, zone, team, or token. The token is write-only. After it is saved, the field clears and Hatch shows the name and set.",
        true,
    ),
}

@Composable
fun Onboarder(kitd: Kitd, scope: CoroutineScope, setToast: (String?) -> Unit, onClose: () -> Unit) {
    val steps = SetupStep.entries
    var step by remember { mutableStateOf(SetupStep.Pair) }
    var moreOpen by remember(step) { mutableStateOf(false) }
    var facts by remember { mutableStateOf<List<Pair<String, String>>>(emptyList()) }
    var profile by remember { mutableStateOf<Profile?>(null) }
    var account by remember { mutableStateOf("") }
    var zone by remember { mutableStateOf("") }
    var team by remember { mutableStateOf("") }
    var token by remember { mutableStateOf("") }
    var tokenSet by remember { mutableStateOf(false) }
    var tokenBusy by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        runCatching { facts = kitd.facts() }
        runCatching { profile = kitd.profile() }
    }
    val factMap = facts.toMap()

    fun closeSetup(saveCloudflare: Boolean) {
        if (busy) return
        val accountNow = account.trim()
        val zoneNow = zone.trim()
        val teamNow = team.trim()
        val secret = token
        busy = true
        error = null
        scope.launch {
            try {
                if (saveCloudflare) {
                    if (accountNow.isNotBlank()) kitd.setConfig("cloudflare.account_id", accountNow, "cloudflare")
                    if (zoneNow.isNotBlank()) kitd.setConfig("cloudflare.zone", zoneNow, "cloudflare")
                    if (teamNow.isNotBlank()) kitd.setConfig("cloudflare.team_name", teamNow, "cloudflare")
                    if (secret.isNotBlank()) {
                        kitd.setSecret("CLOUDFLARE_API_TOKEN", secret)
                        token = ""
                        tokenSet = true
                    }
                }
                try {
                    kitd.setConfig("ui.onboarded", "true", null)
                } catch (e: KitdError) {
                    setToast("Setup failed: ${e.message}")
                }
                onClose()
            } catch (e: KitdError) {
                error = e.message
                busy = false
            }
        }
    }

    fun saveToken() {
        val secret = token
        if (secret.isBlank() || tokenBusy) return
        tokenBusy = true
        error = null
        scope.launch {
            try {
                kitd.setSecret("CLOUDFLARE_API_TOKEN", secret)
                token = ""
                tokenSet = true
            } catch (e: KitdError) {
                error = e.message
            } finally {
                tokenBusy = false
            }
        }
    }

    BackHandler {
        if (busy) return@BackHandler
        if (step.ordinal > 0) step = steps[step.ordinal - 1] else closeSetup(false)
    }

    Box(
        Modifier.fillMaxSize().background(K.bg).clickable(
            interactionSource = remember { MutableInteractionSource() },
            indication = null,
            onClick = {},
        ),
    ) {
        Column(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(16.dp)) {
            Text("${step.ordinal + 1} of ${steps.size}", color = K.faint, fontSize = 12.sp)
            Text(step.title, color = K.text, fontSize = 26.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 4.dp))
            if (step.optional) Text("Optional", color = K.faint, fontSize = 12.sp, modifier = Modifier.padding(top = 2.dp))
            Text(step.purpose, color = K.text, fontSize = 15.sp, lineHeight = 21.sp, modifier = Modifier.padding(top = 12.dp))
            Text(step.after, color = K.muted, fontSize = 14.sp, lineHeight = 20.sp, modifier = Modifier.padding(top = 6.dp))
            when (step) {
                SetupStep.Phone -> PhoneStep(profile, factMap)
                SetupStep.Security -> SecurityStep()
                SetupStep.Cloudflare -> CloudflareStep(account, zone, team, token, tokenSet, tokenBusy,
                    onAccount = { account = it }, onZone = { zone = it }, onTeam = { team = it }, onToken = { token = it },
                    onSaveToken = { saveToken() })
                else -> Unit
            }
            Text(if (moreOpen) "Less" else "More", color = K.muted, fontSize = 14.sp,
                modifier = Modifier.padding(top = 14.dp).clickable { moreOpen = !moreOpen })
            if (moreOpen) {
                if (step == SetupStep.Phone) ProfileNotes(profile)
                else Text(step.more, color = K.muted, fontSize = 14.sp, lineHeight = 20.sp, modifier = Modifier.padding(top = 8.dp))
            }
            error?.let { Text(it, color = K.bad, fontSize = 13.sp, modifier = Modifier.padding(top = 12.dp)) }
            Spacer(Modifier.height(20.dp))
            if (step.ordinal > 0) {
                Row(
                    Modifier.clickable { if (!busy) step = steps[step.ordinal - 1] }.padding(bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.AutoMirrored.Filled.ArrowBack, null, tint = K.muted, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("Back", color = K.muted, fontSize = 14.sp)
                }
            }
            val last = step == steps.last()
            PrimaryButton(if (busy) "Saving…" else if (last) "Finish" else "Next", Modifier.fillMaxWidth()) {
                if (busy) return@PrimaryButton
                if (last) closeSetup(true) else step = steps[step.ordinal + 1]
            }
            if (step.optional) {
                Text("Skip", color = K.muted, fontSize = 15.sp, textAlign = TextAlign.Center,
                    modifier = Modifier.fillMaxWidth().clickable {
                        if (busy) return@clickable
                        if (last) closeSetup(false) else step = steps[step.ordinal + 1]
                    }.padding(vertical = 12.dp))
            }
            Text("Not now", color = K.muted, fontSize = 15.sp, textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().clickable { closeSetup(false) }.padding(vertical = 12.dp))
        }
    }
}

@Composable
private fun SecurityStep() {
    Column(Modifier.padding(top = 12.dp)) {
        listOf(
            "localhost — the daemon binds to this phone only.",
            "read — reads only, no shell.",
            "ask — approve every action that is not a read.",
            "allow — kit and shell run with no approval.",
        ).forEach { line ->
            Text(line, color = K.text, fontSize = 15.sp, lineHeight = 21.sp, modifier = Modifier.padding(top = 6.dp))
        }
    }
}

@Composable
private fun PhoneStep(profile: Profile?, facts: Map<String, String>) {
    val sku = profile?.skuRamGb ?: 0.0
    val ram = phoneRamLine(sku, facts["memory.total_gb"])
    Column(Modifier.padding(top = 12.dp)) {
        FactLine("Model", factText(facts, "device.model"))
        FactLine("Android", factText(facts, "android.release"))
        if (sku == 12.0) {
            Text(ram, color = K.text, fontSize = 16.sp, fontWeight = FontWeight.Medium, modifier = Modifier.padding(top = 8.dp))
        } else {
            profile?.name?.takeIf { it.isNotBlank() }?.let {
                Text(it, color = K.text, fontSize = 16.sp, modifier = Modifier.padding(top = 8.dp))
            }
            if (ram.isNotEmpty()) FactLine("RAM", ram)
        }
        profile?.problems?.forEach {
            Text(it, color = K.warn, fontSize = 13.sp, modifier = Modifier.padding(top = 6.dp))
        }
    }
}

@Composable
private fun ProfileNotes(profile: Profile?) {
    Column(Modifier.padding(top = 8.dp)) {
        when {
            profile == null -> Text("Profile notes are not available.", color = K.muted, fontSize = 14.sp)
            profile.notes.isEmpty() -> Text("No notes for this phone.", color = K.muted, fontSize = 14.sp)
            else -> profile.notes.forEach {
                Text("• $it", color = K.muted, fontSize = 14.sp, lineHeight = 20.sp, modifier = Modifier.padding(top = 4.dp))
            }
        }
    }
}

@Composable
private fun CloudflareStep(
    account: String, zone: String, team: String, token: String, tokenSet: Boolean, busy: Boolean,
    onAccount: (String) -> Unit, onZone: (String) -> Unit, onTeam: (String) -> Unit, onToken: (String) -> Unit,
    onSaveToken: () -> Unit,
) {
    Column(Modifier.padding(top = 12.dp)) {
        Text("Remote MCP lets a cloud agent reach this phone through a tunnel.", color = K.text, fontSize = 14.sp, lineHeight = 20.sp)
        Text("Workers AI runs models on Cloudflare with the token from the vault.", color = K.text, fontSize = 14.sp, lineHeight = 20.sp, modifier = Modifier.padding(top = 6.dp))
        Text("Access is the login wall in front of that tunnel.", color = K.text, fontSize = 14.sp, lineHeight = 20.sp, modifier = Modifier.padding(top = 6.dp, bottom = 12.dp))
        Field("Account id", account) { onAccount(it) }
        Spacer(Modifier.height(10.dp))
        Field("Zone", zone) { onZone(it) }
        Spacer(Modifier.height(10.dp))
        Field("Team name", team) { onTeam(it) }
        Spacer(Modifier.height(10.dp))
        Field("API token", token, password = true) { onToken(it) }
        Spacer(Modifier.height(10.dp))
        PrimaryButton(if (busy) "Saving…" else "Save token", Modifier.fillMaxWidth()) { onSaveToken() }
        if (tokenSet) {
            Row(Modifier.fillMaxWidth().padding(top = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("CLOUDFLARE_API_TOKEN", color = K.text, fontSize = 15.sp, modifier = Modifier.weight(1f))
                Text("set", color = K.muted, fontSize = 14.sp)
            }
        }
    }
}

@Composable
private fun FactLine(label: String, value: String) {
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        Text(label, color = K.muted, fontSize = 14.sp, modifier = Modifier.weight(0.35f))
        Text(value, color = K.text, fontSize = 14.sp, modifier = Modifier.weight(0.65f))
    }
}

private fun factText(facts: Map<String, String>, key: String): String {
    val v = facts[key]?.trim().orEmpty()
    return if (v.isEmpty() || v == "null") "—" else v
}
