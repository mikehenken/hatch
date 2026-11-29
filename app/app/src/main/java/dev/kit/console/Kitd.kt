package dev.kit.console

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

data class Proc(
    val pid: Int, val name: String, val cmd: String, val cpu: Double, val rss: Long,
    val uptime: Long, val side: String, val protected: Boolean, val module: String, val service: String,
    val user: String = "", val pkg: String = "", val kind: String = "",
) {
    /** comm can be a version string (Claude Code shows "2.1.325"); fall back to the binary name. */
    val display: String
        get() {
            val bin = cmd.substringBefore(' ').substringAfterLast('/')
            return if (name.isBlank() || name.matches(Regex("[0-9.]+"))) bin.ifBlank { name } else name
        }
}

data class AndroidStatus(val connected: Boolean, val error: String)

data class Svc(
    val module: String, val name: String, val title: String, val category: String, val running: Boolean,
    val port: Int?, val rss: Long, val cpu: Double, val pids: List<Int>, val canStart: Boolean,
)

/** What an open script hands back. `copy` and `openUrl` may be one-time credentials: never shown or stored. */
data class Handoff(val message: String, val openUrl: String, val copy: String, val openApp: String)

data class OpenAction(val label: String, val kind: String, val target: String, val store: String)

data class ModCommand(val name: String, val kind: String = "", val summary: String = "")

data class Mod(
    val id: String, val name: String, val version: String, val category: String, val side: String,
    val summary: String, val source: String, val installed: Boolean, val blockers: List<String>,
    val provides: List<String>, val consumes: List<String>, val network: String, val privileges: List<String>,
    val opens: List<OpenAction> = emptyList(),
    val commands: List<ModCommand> = emptyList(),
)

data class CfgVal(val key: String, val value: String, val layer: String, val file: String)
data class SchemaEntry(
    val type: String, val options: List<String>, val optionHelp: Map<String, String>,
    val min: Double?, val max: Double?, val help: String, val restart: Boolean,
)
data class Cfg(val values: List<CfgVal>, val errors: List<String>, val file: String, val locked: List<String>,
               val schema: Map<String, SchemaEntry> = emptyMap())
data class JEntry(val t: Double, val who: String, val action: String, val target: String, val detail: String, val ok: Boolean)
data class Health(val memTotal: Long, val memFree: Long)
data class Doc(val path: String, val title: String, val group: String)
data class DocExport(val markdown: String = "", val saved: String = "")
data class Profile(
    val id: String = "", val name: String = "", val notes: List<String> = emptyList(),
    val problems: List<String> = emptyList(), val skuRamGb: Double = 0.0,
)
data class Listener(val addr: String, val port: Int, val owner: String, val exposed: Boolean)

data class Approval(val id: String, val action: String, val detail: String, val expires: Long)
data class SecretRow(val name: String, val set: Boolean, val purpose: String)
data class RemoteState(val approvals: List<Approval>, val enabled: Boolean, val securityLevel: String)

class KitdError(msg: String) : Exception(msg)

/** Client for the kit daemon on 127.0.0.1. Token required; browser requests are refused by the daemon. */
class Kitd(private val token: String, private val base: String = "http://127.0.0.1:8765") {

    private suspend fun call(method: String, path: String, body: String? = null, timeoutMs: Int = 8000): JSONObject =
        withContext(Dispatchers.IO) {
            val c = URL(base + path).openConnection() as HttpURLConnection
            try {
                c.requestMethod = method
                c.connectTimeout = 1500
                c.readTimeout = timeoutMs
                c.setRequestProperty("Authorization", "Bearer $token")
                c.setRequestProperty("X-Kit-Client", "app")
                if (body != null) {
                    c.doOutput = true
                    c.setRequestProperty("Content-Type", "application/json")
                    c.outputStream.use { it.write(body.toByteArray()) }
                }
                val code = c.responseCode
                val text = (if (code < 400) c.inputStream else c.errorStream)?.bufferedReader()?.readText() ?: "{}"
                val json = if (text.trimStart().startsWith("{")) JSONObject(text) else JSONObject().put("raw", text)
                if (code >= 400) {
                    val err = json.optString("error", "HTTP $code")
                    val out = json.optString("output", "")
                    throw KitdError(if (out.isNotBlank()) "$err\n\n$out" else err)
                }
                json
            } catch (e: KitdError) {
                throw e
            } catch (e: Exception) {
                throw KitdError("Kit daemon not reachable on 127.0.0.1:8765")
            } finally {
                c.disconnect()
            }
        }

    private fun strings(a: JSONArray?) = if (a == null) emptyList() else (0 until a.length()).map { a.getString(it) }
    private fun keys(o: JSONObject?) = o?.keys()?.asSequence()?.toList()?.sorted() ?: emptyList()
    private fun enc(s: String) = URLEncoder.encode(s, "UTF-8")

    suspend fun health(): Health {
        val o = call("GET", "/v1/health")
        return Health(o.optLong("mem_total"), o.optLong("mem_free"))
    }

    suspend fun processes(): List<Proc> = processesWith(false).first

    /** With android=true the daemon adds every process on the phone (over wireless debugging). */
    suspend fun processesWith(android: Boolean): Pair<List<Proc>, AndroidStatus?> {
        val o = call("GET", "/v1/processes" + if (android) "?android=1" else "")
        val arr = o.getJSONArray("processes")
        val list = (0 until arr.length()).map { i ->
            val p = arr.getJSONObject(i)
            Proc(p.getInt("pid"), p.optString("name"), p.optString("cmd"), p.optDouble("cpu", 0.0),
                p.optLong("rss"), p.optLong("uptime"), p.optString("side"), p.optBoolean("protected"),
                p.optString("module"), p.optString("service"), p.optString("user"), p.optString("package"), p.optString("kind"))
        }
        val a = o.optJSONObject("android")
        return list to a?.let { AndroidStatus(it.optBoolean("connected"), it.optString("error")) }
    }

    /** Stop another app over adb: "stop" = force stop, "kill" = end it if it is in the background. */
    suspend fun appAction(pkg: String, action: String): String =
        call("POST", "/v1/android/apps/${enc(pkg)}/$action", timeoutMs = 30_000).optString("output")

    suspend fun androidConnect(): Pair<Boolean, String> =
        call("POST", "/v1/android/connect", timeoutMs = 90_000).let { it.optBoolean("connected") to it.optString("message") }

    suspend fun kill(pid: Int, signal: String, force: Boolean = false, tree: Boolean = false) {
        call("POST", "/v1/processes/$pid/kill?signal=$signal" + (if (force) "&force=1" else "") + (if (tree) "&tree=1" else ""))
    }

    suspend fun services(): List<Svc> {
        val arr = call("GET", "/v1/services").optJSONArray("services") ?: JSONArray()
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            val p = o.optJSONArray("pids")
            Svc(o.getString("module"), o.getString("name"), o.getString("title"), o.optString("category"),
                o.getBoolean("running"), o.optInt("port").takeIf { it > 0 }, o.optLong("rss"), o.optDouble("cpu", 0.0),
                if (p == null) emptyList() else (0 until p.length()).map { p.getInt(it) }, o.optBoolean("can_start"))
        }
    }

    suspend fun serviceAction(module: String, action: String): String =
        call("POST", "/v1/services/${enc(module)}/$action", timeoutMs = 120_000).optString("output")

    suspend fun modules(): List<Mod> {
        val arr = call("GET", "/v1/modules").optJSONArray("modules") ?: JSONArray()
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            val risk = o.optJSONObject("risk")
            val opens = o.optJSONArray("open")?.let { a ->
                (0 until a.length()).map { j ->
                    a.getJSONObject(j).let { OpenAction(it.optString("label"), it.optString("kind"), it.optString("target"), it.optString("store")) }
                }
            } ?: emptyList()
            val commands = o.optJSONArray("commands")?.let { a ->
                (0 until a.length()).mapNotNull { j ->
                    a.optJSONObject(j)?.let { ModCommand(it.optString("name"), it.optString("kind"), it.optString("summary")) }
                }
            } ?: emptyList()
            Mod(o.getString("id"), o.optString("name"), o.optString("version"), o.optString("category"),
                o.optString("side"), o.optString("summary"), o.optString("source"), o.optBoolean("installed"),
                strings(o.optJSONArray("blockers")), keys(o.optJSONObject("provides")), keys(o.optJSONObject("consumes")),
                risk?.optString("network") ?: "", strings(risk?.optJSONArray("privileges")),
                opens, commands)
        }
    }

    /** Registers a program already on the phone. A missing binary fails with "not on this phone". */
    suspend fun adopt(name: String, kind: String, bin: String) {
        call("POST", "/v1/modules/adopt", JSONObject().put("name", name).put("kind", kind).put("bin", bin).toString())
    }

    /** Runs a module command whose kind is kit. */
    suspend fun runCommand(id: String, command: String): String =
        call("POST", "/v1/modules/${enc(id)}/run/${enc(command)}", timeoutMs = 600_000).optString("output")

    /** Runs a module's open script. Returns (message, link): the link may carry a one-time credential,
     *  so it is only handed to an Intent, never shown or stored. */
    suspend fun openScript(id: String, index: Int): Handoff =
        call("POST", "/v1/modules/${enc(id)}/open?i=$index", timeoutMs = 120_000).let {
            Handoff(it.optString("output"), it.optString("open_url"), it.optString("copy"), it.optString("open_app"))
        }

    suspend fun moduleAction(id: String, action: String): String =
        call("POST", "/v1/modules/${enc(id)}/$action", timeoutMs = 600_000).optString("output")

    suspend fun config(feature: String?): Cfg {
        val o = call("GET", if (feature == null) "/v1/config" else "/v1/config/${enc(feature)}")
        val vals = o.optJSONObject("values") ?: JSONObject()
        val list = keys(vals).map { k ->
            val v = vals.getJSONObject(k)
            CfgVal(k, v.opt("value")?.toString() ?: "", v.optString("layer"), v.optString("file"))
        }
        val sch = o.optJSONObject("schema") ?: JSONObject()
        val schema = keys(sch).associateWith { k ->
            val e = sch.getJSONObject(k)
            val oh = e.optJSONObject("option_help")
            SchemaEntry(e.optString("type", "text"), strings(e.optJSONArray("options")),
                keys(oh).associateWith { oh!!.getString(it) },
                if (e.has("min")) e.getDouble("min") else null, if (e.has("max")) e.getDouble("max") else null,
                e.optString("help"), e.optBoolean("restart"))
        }
        return Cfg(list, strings(o.optJSONArray("errors")), o.optString("file"), strings(o.optJSONArray("locked")), schema)
    }

    suspend fun setConfig(key: String, value: String, feature: String?) {
        val body = JSONObject().put("key", key).put("value", value).put("feature", feature ?: "").toString()
        call("POST", "/v1/config", body)
    }

    suspend fun journal(limit: Int = 100): List<JEntry> {
        val arr = call("GET", "/v1/journal?limit=$limit").optJSONArray("entries") ?: JSONArray()
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            JEntry(o.optDouble("t"), o.optString("who"), o.optString("action"), o.optString("target"),
                o.optString("detail"), o.optBoolean("ok"))
        }
    }

    suspend fun facts(): List<Pair<String, String>> {
        val o = call("GET", "/v1/facts")
        return keys(o).map { it to o.get(it).toString() }
    }

    suspend fun profile(): Profile {
        val o = call("GET", "/v1/profile")
        return Profile(o.optString("id"), o.optString("name"), strings(o.optJSONArray("notes")),
            strings(o.optJSONArray("problems")), o.optDouble("sku_ram_gb", 0.0))
    }

    suspend fun docs(): List<Doc> {
        val arr = call("GET", "/v1/docs").optJSONArray("docs") ?: JSONArray()
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            Doc(o.getString("path"), o.optString("title"), o.optString("group"))
        }
    }

    suspend fun searchDocs(q: String): List<Hit> {
        val arr = call("GET", "/v1/docs/search?q=${enc(q)}").optJSONArray("hits") ?: JSONArray()
        return (0 until arr.length()).map { i -> arr.getJSONObject(i).let {
            Hit(it.getString("path"), it.optString("title"), it.optInt("line"), it.optString("text")) } }
    }

    suspend fun doc(path: String): String = call("GET", "/v1/doc?path=${enc(path)}").optString("markdown")

    suspend fun createDoc(title: String, group: String, body: String? = null): String {
        val payload = JSONObject().put("title", title).put("group", group)
        if (!body.isNullOrEmpty()) payload.put("body", body)
        return call("POST", "/v1/docs", payload.toString(), timeoutMs = 30_000).optString("path")
    }

    /** Writes a copy on the phone and returns the raw Markdown. Call this only when the user exports. */
    suspend fun exportDoc(path: String): DocExport {
        val o = call("POST", "/v1/docs/export", JSONObject().put("path", path).toString(), timeoutMs = 30_000)
        return DocExport(o.optString("markdown"), o.optString("saved"))
    }

    suspend fun exposure(): List<Listener> {
        val arr = call("GET", "/v1/exposure").optJSONArray("listeners") ?: JSONArray()
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            Listener(o.optString("addr"), o.optInt("port"), o.optString("owner"), o.optBoolean("exposed"))
        }
    }

    /** Memory history: (unix seconds, free bytes). */
    suspend fun metrics(hours: Int = 6): List<Pair<Long, Long>> {
        val arr = call("GET", "/v1/metrics?hours=$hours").optJSONArray("samples") ?: JSONArray()
        return (0 until arr.length()).map { i -> arr.getJSONObject(i).let { it.optLong("t") to it.optLong("mem_free") } }
    }

    /** Pending requests from the remote agent, kill switch, and security level. */
    suspend fun remoteState(): RemoteState {
        val o = call("GET", "/v1/approvals")
        val arr = o.optJSONArray("approvals") ?: JSONArray()
        val list = (0 until arr.length()).map { i ->
            arr.getJSONObject(i).let { Approval(it.optString("id"), it.optString("action"), it.optString("detail"), it.optLong("expires")) }
        }
        return RemoteState(list, o.optBoolean("remote_enabled"), o.optString("security_level", "ask"))
    }

    /** @deprecated use remoteState */
    suspend fun approvals(): Pair<List<Approval>, Boolean> {
        val r = remoteState()
        return r.approvals to r.enabled
    }

    suspend fun decide(id: String, approve: Boolean) {
        call("POST", "/v1/approvals/$id/" + if (approve) "approve" else "deny")
    }

    suspend fun secrets(): List<SecretRow> {
        val arr = call("GET", "/v1/secrets", timeoutMs = 30_000).optJSONArray("secrets") ?: JSONArray()
        return (0 until arr.length()).map { i ->
            arr.getJSONObject(i).let { SecretRow(it.optString("name"), it.optBoolean("set"), it.optString("purpose")) }
        }
    }

    suspend fun setSecret(name: String, value: String) {
        call("PUT", "/v1/secrets/${enc(name)}", JSONObject().put("value", value).toString(), timeoutMs = 60_000)
    }

    suspend fun unsetSecret(name: String) {
        call("DELETE", "/v1/secrets/${enc(name)}", timeoutMs = 30_000)
    }

    /** Raw value after the app unlocked the device. Never log or toast this. */
    suspend fun revealSecret(name: String): String =
        call("GET", "/v1/secrets/${enc(name)}/value", timeoutMs = 30_000).optString("value")

    suspend fun lockdown(ssh: Boolean): List<String> =
        strings(call("POST", "/v1/lockdown" + if (ssh) "?ssh=1" else "", timeoutMs = 120_000).optJSONArray("stopped"))
}

fun fmtMem(bytes: Long): String {
    val mb = bytes / 1048576.0
    return if (mb >= 1024) "%.1f GB".format(mb / 1024) else "%.0f MB".format(mb)
}

fun fmtAge(s: Long): String = when {
    s < 60 -> "${s}s"
    s < 3600 -> "${s / 60}m"
    s < 86400 -> "${s / 3600}h"
    else -> "${s / 86400}d"
}
