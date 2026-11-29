#!/data/data/com.termux/files/usr/bin/python3
"""kitd spike: minimal kit daemon for the native app build proof.

Runs in Termux (not the proot guest) so it can see every Termux-uid process,
including the guest's. Binds 127.0.0.1 only and requires a bearer token.

  GET  /v1/health
  GET  /v1/processes          list with cpu%, rss, uptime, side
  GET  /v1/services           a few known services, running or not
  POST /v1/processes/<pid>/kill?signal=TERM|KILL

Token: ~/.config/kit/token (created on first run, mode 600).
"""
import json, os, secrets, signal, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs

PORT = int(os.environ.get("KITD_PORT", "8765"))
CFG = os.path.expanduser("~/.config/kit")
TOKEN_FILE = os.path.join(CFG, "token")
CLK = os.sysconf("SC_CLK_TCK")
PAGE = os.sysconf("SC_PAGE_SIZE")
ME = os.getuid()
PROTECTED = {"kitd.py", "sshd", "com.termux"}

SERVICES = [  # name, match on cmdline substring, port
    ("sshd", "sshd", 8022),
    ("GPU image server", "sd-server", 1234),
    ("ComfyUI", "ComfyUI/main.py", 8188),
    ("Termux:X11", "termux-x11", None),
    ("Cursor desktop", "/usr/share/cursor/cursor", None),
    ("Claude Code", "claude", None),
    ("kitd", "kitd.py", PORT),
]


def token():
    os.makedirs(CFG, exist_ok=True)
    if not os.path.exists(TOKEN_FILE):
        with open(TOKEN_FILE, "w") as f:
            f.write(secrets.token_urlsafe(24))
        os.chmod(TOKEN_FILE, 0o600)
    return open(TOKEN_FILE).read().strip()


def boot_time():
    # /proc/stat and /proc/uptime are both denied to apps on Android 17.
    # CLOCK_BOOTTIME is a syscall, and process starttime is counted on the same clock.
    return time.time() - time.clock_gettime(time.CLOCK_BOOTTIME)


BTIME = boot_time()
_prev = {}  # pid -> (cpu ticks, wall time)


def read_procs():
    out, now = [], time.time()
    for d in os.listdir("/proc"):
        if not d.isdigit():
            continue
        pid = int(d)
        try:
            st = os.stat(f"/proc/{pid}")
            if st.st_uid != ME:
                continue
            raw = open(f"/proc/{pid}/stat").read()
            name = raw[raw.index("(") + 1: raw.rindex(")")]
            f = raw[raw.rindex(")") + 2:].split()
            state, ppid = f[0], int(f[1])
            ticks = int(f[11]) + int(f[12])
            start = BTIME + int(f[19]) / CLK
            rss = int(f[21]) * PAGE
            cmd = open(f"/proc/{pid}/cmdline", "rb").read().replace(b"\0", b" ").decode(errors="replace").strip()
        except (OSError, ValueError, IndexError):
            continue
        p = _prev.get(pid)
        cpu = 0.0
        if p and now > p[1]:
            cpu = max(0.0, (ticks - p[0]) / CLK / (now - p[1]) * 100)
        _prev[pid] = (ticks, now)
        side = "guest" if ("proot" in cmd or cmd.startswith("/usr/") or cmd.startswith("/root/")) else "termux"
        out.append({
            "pid": pid, "ppid": ppid, "name": name, "cmd": cmd or f"[{name}]",
            "state": state, "cpu": round(cpu, 1), "rss": rss,
            "uptime": int(now - start), "side": side,
            "protected": name in PROTECTED or pid == os.getpid(),
        })
    for gone in set(_prev) - {p["pid"] for p in out}:
        _prev.pop(gone, None)
    return out


def services(procs):
    res = []
    for name, match, port in SERVICES:
        hits = [p for p in procs if match in p["cmd"]]
        res.append({
            "name": name, "running": bool(hits), "port": port,
            "pids": [p["pid"] for p in hits],
            "rss": sum(p["rss"] for p in hits),
        })
    return res


class H(BaseHTTPRequestHandler):
    server_version = "kitd/0.0-spike"

    def _send(self, code, obj):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _auth(self):
        if self.headers.get("Authorization") != f"Bearer {TOKEN}":
            self._send(401, {"error": "bad token"})
            return False
        if self.headers.get("Origin"):  # browsers send Origin; the app does not
            self._send(403, {"error": "browser requests refused"})
            return False
        return True

    def do_GET(self):
        if not self._auth():
            return
        path = urlparse(self.path).path
        if path == "/v1/health":
            self._send(200, {"ok": True, "pid": os.getpid()})
        elif path == "/v1/processes":
            self._send(200, {"processes": read_procs(), "time": time.time()})
        elif path == "/v1/services":
            self._send(200, {"services": services(read_procs())})
        else:
            self._send(404, {"error": "not found"})

    def do_POST(self):
        if not self._auth():
            return
        u = urlparse(self.path)
        parts = u.path.strip("/").split("/")
        if len(parts) == 4 and parts[:2] == ["v1", "processes"] and parts[3] == "kill":
            try:
                pid = int(parts[2])
            except ValueError:
                return self._send(400, {"error": "bad pid"})
            sig = parse_qs(u.query).get("signal", ["TERM"])[0].upper()
            if sig not in ("TERM", "KILL"):
                return self._send(400, {"error": "signal must be TERM or KILL"})
            procs = {p["pid"]: p for p in read_procs()}
            p = procs.get(pid)
            if not p:
                return self._send(404, {"error": "no such process (or not ours)"})
            if p["protected"] and parse_qs(u.query).get("force", ["0"])[0] != "1":
                return self._send(409, {"error": f"{p['name']} is protected; confirm with force=1"})
            try:
                os.kill(pid, signal.SIGTERM if sig == "TERM" else signal.SIGKILL)
            except OSError as e:
                return self._send(500, {"error": str(e)})
            with open(os.path.join(CFG, "journal.jsonl"), "a") as j:
                j.write(json.dumps({"t": time.time(), "who": "app", "action": "kill",
                                    "pid": pid, "name": p["name"], "signal": sig}) + "\n")
            return self._send(200, {"ok": True})
        self._send(404, {"error": "not found"})

    def log_message(self, *a):
        pass


if __name__ == "__main__":
    TOKEN = token()
    read_procs()  # prime cpu deltas
    print(f"kitd spike on 127.0.0.1:{PORT}")
    ThreadingHTTPServer(("127.0.0.1", PORT), H).serve_forever()
