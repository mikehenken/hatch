#!/usr/bin/env python3
"""Generate the modules that wrap the rest of the fold7 setup (2026-11-17)."""
import os, stat, textwrap
ROOT = os.path.join(os.path.dirname(__file__), "..", "modules")
G = "proot-distro login ubuntu --shared-tmp --bind /data/data/com.termux/files/home:/home/termux --"

def mod(id, name, version, category, side, summary, *, provides=None, consumes=None, services=None,
        requires=None, inherits=("logging",), network="localhost", privileges=(), downloads=(),
        scripts=None, defaults=None, conflicts=None):
    d = os.path.join(ROOT, id); os.makedirs(d, exist_ok=True)
    t = [f'schema = 1', 'kit_api = ">=1 <2"', f'id = "{id}"', f'name = "{name}"', f'version = "{version}"',
         f'category = "{category}"', f'side = "{side}"', f'summary = "{summary}"', ""]
    if requires:
        t.append("[requires]"); t += [f"{k} = {v}" for k, v in requires.items()]; t.append("")
    if provides:
        t.append("[provides]"); t += [f'"{k}" = {{ version = 1, endpoint = "{v}" }}' for k, v in provides.items()]; t.append("")
    if consumes:
        t.append("[consumes]"); t += [f'"{k}" = {{ version = 1{", optional = true" if opt else ""} }}' for k, opt in consumes.items()]; t.append("")
    if conflicts:
        t += ["[conflicts]", "running = [" + ", ".join(f'"{c}"' for c in conflicts) + "]", ""]
    t += ["[config]", "inherits = [" + ", ".join(f'"{i}"' for i in inherits) + "]", ""]
    for s in services or []:
        t += ["[[services]]", f'name = "{s["name"]}"', f'match = "{s["match"]}"']
        if s.get("port"): t.append(f'port = {s["port"]}')
        t += [f'autostart = {"true" if s.get("autostart") else "false"}', ""]
    t += ["[risk]", f'network = "{network}"',
          "downloads = [" + ", ".join(f'"{x}"' for x in downloads) + "]",
          "privileges = [" + ", ".join(f'"{x}"' for x in privileges) + "]", ""]
    open(os.path.join(d, "module.toml"), "w").write("\n".join(t))
    if defaults: open(os.path.join(d, "defaults.toml"), "w").write(defaults)
    base = {"remove": f'echo "kit stops tracking {name}; nothing is deleted"'}
    base.update(scripts or {})
    for n, body in base.items():
        p = os.path.join(d, n)
        open(p, "w").write("#!/bin/bash\n" + textwrap.dedent(body).strip() + "\n")
        os.chmod(p, os.stat(p).st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)

def guest_cli(id, name, cmd, summary, cap, install_hint, network="internet"):
    mod(id, name, "1.0.0", "agent", "guest", summary, provides={cap: f"cli:{cmd}"},
        consumes={"secrets.broker": True}, network=network,
        scripts={"install": f'{G} bash -lc "command -v {cmd}" >/dev/null && echo "{cmd} present" || {{ echo "not installed: {install_hint}"; exit 1; }}',
                 "doctor": f'v=$({G} bash -lc "timeout 20 {cmd} --version 2>&1 | head -1") && [ -n "$v" ] && echo "$v" || {{ echo "{cmd} not answering: {install_hint}"; exit 1; }}'})

# ---- Claude Code Remote Control ----
mod("remote-control", "Claude Remote Control", "1.0.0", "agent", "guest",
    "Claude Code session named fold7 that you drive from the Claude app; started at boot in tmux rc",
    provides={"agent.remote-control": "claude.ai/code session fold7"}, consumes={"agent.claude": False},
    services=[{"name": "rc", "match": "claude remote-control", "autostart": True}], network="internet",
    scripts={
        "install": 'grep -q fold7-rc ~/.termux/boot/00-fold7.sh && echo "starts at boot (~/.termux/boot/00-fold7.sh)" || echo "not in the boot script"',
        "doctor": 'pgrep -f "[c]laude remote-control" >/dev/null && echo "running (tmux rc); open the Claude app > Code > fold7" || { echo "not running: kit start remote-control"; exit 1; }',
        "start": f'''pgrep -f "[c]laude remote-control" >/dev/null && {{ echo "already running"; exit 0; }}
            tmux new -d -s rc "{G} bash -lc fold7-rc" && echo "started in tmux session rc"''',
        "stop": 'tmux kill-session -t rc 2>/dev/null; pkill -f "[c]laude remote-control"; echo "stopped (the Claude app will show fold7 offline)"'})

# ---- Claude Code itself ----
mod("claude-code", "Claude Code", "1.0.0", "agent", "guest",
    "Claude Code CLI in the guest, with phone notifications from hooks and the claude widget",
    provides={"agent.claude": "cli:claude"}, consumes={"secrets.broker": True, "kit.api": True}, network="internet",
    scripts={"install": f'{G} bash -lc "command -v claude" >/dev/null && echo present || {{ echo "install: curl -fsSL https://claude.ai/install.sh | bash (guest)"; exit 1; }}',
             "doctor": f'''v=$({G} bash -lc "timeout 20 claude --version 2>&1 | head -1") || {{ echo "claude not answering"; exit 1; }}
                 h=$({G} bash -lc "grep -c fold7-notify /root/.claude/settings.json 2>/dev/null")
                 echo "$v · notification hooks: ${{h:-0}}"'''})

# ---- OpenCode server ----
mod("opencode", "OpenCode", "2.3.0", "agent", "guest",
    "OpenCode 2 background server and web UI on 127.0.0.1:4096 (password in its own service.json)",
    provides={"agent.opencode": "cli:opencode", "agent.opencode.server": "http://127.0.0.1:4096"},
    consumes={"secrets.broker": True}, services=[{"name": "server", "match": "opencode serve", "port": 4096}],
    inherits=("logging", "security.bind", "resources.autostart"), network="internet",
    scripts={"install": f'{G} bash -lc "command -v opencode" >/dev/null && echo present || {{ echo "install via setup/fold-ubuntu-ai.sh"; exit 1; }}',
             "doctor": '''c=$(curl -s -o /dev/null -m 3 -w '%{http_code}' http://127.0.0.1:4096/)
                 case "$c" in 200|401) echo "server answering on 4096 (login required)";; *) echo "installed, server not running";; esac''',
             "start": f'''c=$(curl -s -o /dev/null -m 3 -w '%{{http_code}}' http://127.0.0.1:4096/); case "$c" in 200|401) echo "already running"; exit 0;; esac
                 tmux kill-session -t opencode 2>/dev/null
                 tmux new -d -s opencode "{G} /usr/local/bin/fold7-opencode serve 2>&1 | grep -v -i password > $HOME/.fold7-opencode.log"
                 for i in $(seq 1 30); do c=$(curl -s -o /dev/null -m 2 -w '%{{http_code}}' http://127.0.0.1:4096/); case "$c" in 200|401) echo "started on 4096; sign in with the OpenCode widget"; exit 0;; esac; sleep 1; done
                 echo "did not answer in 30 s: see ~/.fold7-opencode.log"; exit 1''',
             "stop": f'{G} /usr/local/bin/fold7-opencode stop >/dev/null 2>&1; tmux kill-session -t opencode 2>/dev/null; echo stopped'})

# ---- code-server ----
mod("code-server", "VS Code (code-server)", "4.139.1", "editor", "guest",
    "Offline VS Code in the browser on 127.0.0.1:8080, workspace ~/code",
    provides={"editor.web": "http://127.0.0.1:8080"}, services=[{"name": "code-server", "match": "code-server", "port": 8080}],
    inherits=("logging", "security.bind", "resources.autostart"), defaults='[service]\nworkspace = "/home/termux/code"\n',
    scripts={"install": f'{G} bash -lc "command -v code-server" >/dev/null && echo present || {{ echo "install via setup/fold-ubuntu-dev.sh"; exit 1; }}',
             "doctor": 'curl -fs -o /dev/null -m 3 http://127.0.0.1:8080/healthz && echo "answering on 8080" || echo "installed, not running"',
             "start": f'''curl -fs -o /dev/null -m 3 http://127.0.0.1:8080/healthz && {{ echo "already running"; exit 0; }}
                 W=$(echo "$KIT_CONFIG_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("service.workspace","/home/termux/code"))')
                 tmux has-session -t code 2>/dev/null || tmux new -d -s code "{G} bash -lc 'code-server $W'"
                 for i in $(seq 1 40); do curl -fs -o /dev/null http://127.0.0.1:8080/healthz && {{ echo "started: http://127.0.0.1:8080/?folder=$W"; exit 0; }}; sleep 1; done
                 echo "did not answer in 40 s"; exit 1''',
             "stop": 'tmux kill-session -t code 2>/dev/null; pkill -f "[c]ode-server"; echo stopped'})

# ---- T3 Code (spec specs/t3-code.md, P1) ----
mod("t3-code", "T3 Code", "0.1.9", "agent", "guest",
    "Control plane for Claude, Codex, Cursor and OpenCode: threads, diffs, worktrees. Loopback 127.0.0.1:4787, on demand",
    provides={"agent.control-plane": "http://127.0.0.1:4787"},
    consumes={"agent.claude": True, "agent.opencode.server": True, "secrets.broker": True},
    services=[{"name": "server", "match": "t3 serve", "port": 4787}],
    requires={"ram_gb": 8}, inherits=("logging", "security.bind", "resources.autostart"),
    network="localhost", downloads=["github.com/pingdotgg/t3code"], privileges=["browser tabs without sandbox if enabled"],
    defaults='[service]\nport = 4787\nversion = "0.1.9"   # pinned (spec D9); update deliberately\n\n[t3]\n# approval-required asks before writes (spec D10). full-access makes Claude refuse to run as root.\ndefault_runtime_mode = "approval-required"\n# Use the OpenCode server on this phone (kit module opencode) as the OpenCode provider in T3.\nopencode_provider = true\n# T3 0.1.9 defaults Cursor to disabled and hides the flag; mobile has no Providers screen.\ncursor_provider = true\n',
    scripts={
        "install": f'{G} bash /home/termux/fold7/setup/fold-ubuntu-t3.sh',
        "remove": f'''echo "stopping and untracking T3. To delete it entirely (spec section 12): t3 uninstall && rm -rf /root/.t3"
            tmux kill-session -t t3 2>/dev/null; true''',
        "doctor": f'''v=$({G} bash -lc "t3 --version 2>/dev/null") || {{ echo "t3 not installed: kit install t3-code"; exit 1; }}
            c=$(curl -s -o /dev/null -m 3 -w '%{{http_code}}' http://127.0.0.1:4787/)
            [ "$c" = 200 ] && echo "$v · serving on 127.0.0.1:4787" || echo "$v · installed, not running (on demand: kit start t3-code)"
            [ -n "$KIT_CAP_AGENT_OPENCODE_SERVER" ] && echo "OpenCode server for T3's Server URL: $KIT_CAP_AGENT_OPENCODE_SERVER (spec P2 step 5)"''',
        # Output stays only in tmux scrollback: `t3 serve` prints the pairing token (spec section 7).
        "start": f'''[ "$(curl -s -o /dev/null -m 3 -w '%{{http_code}}' http://127.0.0.1:4787/)" = 200 ] && {{ echo "already running"; exit 0; }}
            # Apply Kit's t3.default_runtime_mode to T3's own settings.json before the server reads it.
            M=$(echo "$KIT_CONFIG_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("t3.default_runtime_mode","approval-required"))')
            OC=$(echo "$KIT_CONFIG_JSON" | python3 -c 'import json,sys; print("on" if json.load(sys.stdin).get("t3.opencode_provider", True) else "off")')
            CU=$(echo "$KIT_CONFIG_JSON" | python3 -c 'import json,sys; print("on" if json.load(sys.stdin).get("t3.cursor_provider", True) else "off")')
            {G} python3 "$KIT_MODULE_DIR/t3_settings.py" "$M" "$OC" "$CU" "${{KIT_CAP_AGENT_OPENCODE_SERVER:-http://127.0.0.1:4096}}" >/dev/null || {{ echo "could not apply T3 settings"; exit 1; }}
            # Clean environment: if the server inherits CLAUDECODE / CLAUDE_CODE_* from a Claude session that
            # started it, every Claude turn it spawns refuses to run ("provider could not start this turn").
            tmux kill-session -t t3 2>/dev/null
            tmux new -d -s t3 "env -u CLAUDECODE -u CLAUDE_PID -u CLAUDE_CODE_SESSION_ID -u CLAUDE_CODE_ENTRYPOINT {G} bash -lc 'for v in \\$(compgen -e | grep -E \\"^CLAUDE\\"); do unset \\$v; done; export T3CODE_SERVER_BROWSER_SANDBOX=0 T3CODE_CLAUDE_PROBE_TIMEOUT_MS=60000 T3CODE_OPENCODE_PROBE_TIMEOUT_MS=60000 T3CODE_CURSOR_PROBE_TIMEOUT_MS=120000; if command -v fold7-secrets >/dev/null && fold7-secrets exec CURSOR_API_KEY -- true >/dev/null 2>&1; then exec fold7-secrets exec CURSOR_API_KEY -- t3 serve --port 4787 --host 127.0.0.1; else exec t3 serve --port 4787 --host 127.0.0.1; fi'"
            for i in $(seq 1 60); do [ "$(curl -s -o /dev/null -m 2 -w '%{{http_code}}' http://127.0.0.1:4787/)" = 200 ] && {{ echo "T3 ready on http://127.0.0.1:4787 (pair: t3 pair in the guest)"; exit 0; }}; sleep 1; done
            echo "no answer in 60 s: tmux attach -t t3"; exit 1''',
        "stop": '''tmux kill-session -t t3 2>/dev/null; pkill -f "[t]3 serve"
            for i in $(seq 1 15); do pgrep -f "[t]3 serve" >/dev/null || { echo "stopped"; exit 0; }; sleep 1; done
            pkill -9 -f "[t]3 serve"; sleep 1; pgrep -f "[t]3 serve" >/dev/null && { echo "still running"; exit 1; } || echo "stopped (forced after 15 s)"'''})

# ---- Happy Coder ----
mod("happy", "Happy Coder", "1.2.6", "agent", "guest",
    "Phone app relay for Claude and Codex sessions, encrypted end to end; dormant until authenticated",
    provides={"agent.relay": "relay:happy"}, consumes={"agent.claude": True}, network="internet",
    downloads=["npm: happy (needs --allow-scripts=happy)"],
    scripts={"install": f'{G} bash -lc "command -v happy" >/dev/null && echo present || {{ echo "install: npm install -g happy --allow-scripts=happy (1.3 GB)"; exit 1; }}',
             "doctor": f'''v=$({G} bash -lc "happy --version 2>/dev/null | head -1") || {{ echo "happy missing"; exit 1; }}
                 a=$({G} bash -lc "happy auth status 2>&1 | grep -E '✓|✗' | head -1 | sed 's/^ *//'"); a=${{a:-auth status unknown (spec P4: happy auth login)}}
                 echo "$v · $a"'''})

# ---- ttyd ----
mod("ttyd", "ttyd web terminal", "1.0.0", "remote-access", "host",
    "Browser view of tmux main. Listens on a private Unix socket for a Cloudflare tunnel; never on a TCP port by default",
    provides={"terminal.web": "unix:/data/data/com.termux/files/usr/var/run/ttyd.sock"},
    services=[{"name": "ttyd", "match": "ttyd -W"}],
    requires={"paths": '["/data/data/com.termux/files/usr/bin/ttyd"]'}, inherits=("logging", "security"),
    network="localhost", privileges=["full shell to whoever reaches it"],
    scripts={"install": 'command -v ttyd >/dev/null || pkg install -y ttyd; ttyd --version | head -1',
             "doctor": 'command -v ttyd >/dev/null || { echo missing; exit 1; }; pgrep -f "[t]tyd -W" >/dev/null && echo "running on $PREFIX/var/run/ttyd.sock" || echo "installed, not running"',
             "start": '''pgrep -f "[t]tyd -W" >/dev/null && { echo "already running"; exit 0; }
                 mkdir -p "$PREFIX/var/run"; rm -f "$PREFIX/var/run/ttyd.sock"
                 # A Unix socket in Termux's private storage: other Android apps cannot connect to it,
                 # unlike 127.0.0.1:7681 (spec D4 keeps 7681 reserved). Publish it with a tunnel + Access.
                 nohup ttyd -W -i "$PREFIX/var/run/ttyd.sock" tmux new -A -s main >/dev/null 2>&1 &
                 sleep 1; echo "started on $PREFIX/var/run/ttyd.sock"''',
             "stop": 'pkill -f "[t]tyd -W"; echo stopped'})

# ---- Remote access: desktop RDP + laptop/desktop SSH through Cloudflare Access ----
mod("remote-access", "Remote desktop and laptop", "1.0.0", "remote-access", "guest",
    "Windows desktop RDP forwarded to localhost:3389 and SSH to laptop and desktop, all through Cloudflare Access; headless desktop session for agents",
    provides={"remote.rdp": "rdp://localhost:3389", "remote.ssh": "fold7-remote ssh|dssh"},
    consumes={"secrets.broker": False, "cloudflare.account": True},
    services=[{"name": "rdp-forward", "match": "cloudflared access rdp", "port": 3389},
              {"name": "desktop-session", "match": "xfreerdp3"}],
    network="internet", privileges=["Windows login from the vault"],
    scripts={"install": f'{G} bash -lc "command -v fold7-remote && command -v fold7-desktop && command -v cloudflared" >/dev/null && echo present || {{ echo "set up by setup/fold-host-setup.sh + runbooks/windows-access.md"; exit 1; }}',
             "doctor": f'timeout 40 {G} bash -lc "fold7-remote check" 2>&1 | tail -4',
             "start": f'''case "${{1:-rdp-forward}}" in
                 rdp-forward)
                   (exec 3<>/dev/tcp/127.0.0.1/3389) 2>/dev/null && {{ echo "already forwarding"; exit 0; }}
                   tmux kill-session -t rdp 2>/dev/null
                   tmux new -d -s rdp "{G} bash -lc 'fold7-remote rdp 3389' > $HOME/.fold7-rdp.log 2>&1"
                   for i in $(seq 1 60); do (exec 3<>/dev/tcp/127.0.0.1/3389) 2>/dev/null && {{ echo "desktop on localhost:3389: open the Windows App"; exit 0; }}; sleep 1; done
                   echo "failed: $(tail -2 $HOME/.fold7-rdp.log)"; exit 1 ;;
                 desktop-session) {G} bash -lc "fold7-desktop start" ;;
                 *) echo "unknown service $1"; exit 1 ;;
               esac''',
             "stop": f'''case "${{1:-}}" in
                 desktop-session) {G} bash -lc "fold7-desktop stop" ;;
                 rdp-forward) tmux kill-session -t rdp 2>/dev/null; pkill -f "[c]loudflared access rdp"; echo stopped ;;
                 *) tmux kill-session -t rdp 2>/dev/null; pkill -f "[c]loudflared access rdp"; {G} bash -lc "fold7-desktop stop" ;;
               esac'''})

# ---- NPU image app ----
mod("npu-image", "NPU image generation", "0.6.5", "local-model", "host",
    "SDXL-Lightning on the Hexagon V79 NPU through the SDXL-NPU app; needs its 2.4 GB model downloaded in-app once",
    provides={"image-gen.npu": "app:com.sdxlnpu.app"}, requires={"paths": '["/data/data/com.termux/files/home/npu-sd/npu.sh"]'},
    network="internet", downloads=["model weights inside the app (~2.4 GB)"],
    scripts={"install": 'echo "sideloaded ~/npu-sd/sdxl-npu-v0.6.5.apk (runbooks/ai-media.md)"',
             "doctor": '''bash ~/npu-sd/npu.sh check >/dev/null 2>&1 && r="runtime ready" || r="runtime check failed"
                 n=$(find /sdcard/Download/sdxl_qnn -type f -size +10M 2>/dev/null | wc -l)
                 [ "$n" -gt 0 ] && echo "$r · model present" || { echo "$r · model NOT downloaded: open SDXL-NPU, tap Download model (roadmap Q4)"; exit 1; }''',
             "start": 'am start -n com.sdxlnpu.app/.MainActivity >/dev/null 2>&1 || monkey -p com.sdxlnpu.app 1 >/dev/null 2>&1; echo "opened the SDXL-NPU app"'})

# ---- other agent CLIs ----
guest_cli("codex", "Codex CLI", "codex", "OpenAI Codex CLI in the guest", "agent.codex", "npm i -g @openai/codex")
guest_cli("gemini", "Gemini CLI", "gemini", "Google Gemini CLI in the guest", "agent.gemini", "npm i -g @google/gemini-cli")
guest_cli("cursor-agent", "Cursor agent CLI", "agent", "Cursor's terminal agent (the cursor-agent CLI) in the guest", "agent.cursor", "curl https://cursor.com/install | bash")
guest_cli("copilot", "GitHub Copilot CLI", "copilot", "GitHub Copilot CLI in the guest", "agent.copilot", "npm i -g @github/copilot")
guest_cli("aider", "Aider", "aider", "Aider pair-programming CLI in the guest", "agent.aider", "uv tool install aider-chat")
guest_cli("muse-code", "Muse Code", "muse", "Meta's Muse Code terminal agent in the guest; shares kit, fold7-secrets and context7 MCP", "agent.muse", "curl -fsSL https://dev.meta.ai/install.sh | bash")
guest_cli("antigravity", "Antigravity CLI", "agy", "Google Antigravity CLI (agy) in the guest", "agent.antigravity", "official installer")

# ---- dev tools ----
mod("dev-tools", "Developer tools", "1.0.0", "editor", "guest",
    "Neovim with LazyVim, git, gh, node, python, go, rust, dotnet, java and the rest of the guest toolset",
    provides={"editor.terminal": "cli:nvim", "runtime.glibc": "proot:ubuntu"}, network="none",
    scripts={"install": 'echo "set up by setup/fold-ubuntu-apt.sh, -bins.sh and -dev.sh"',
             "doctor": f'''{G} bash -lc 'for c in nvim git gh node python3 go rustc java; do command -v $c >/dev/null || m="$m $c"; done; [ -z "$m" ] && echo "nvim git gh node python3 go rustc java present" || {{ echo "missing:$m"; exit 1; }}' '''})

# ---- backup ----
mod("backup", "Encrypted backup", "1.0.0", "cloud", "both",
    "Full phone backup: Termux half, then age-encrypted upload to your R2 bucket",
    provides={"backup": "r2:fold7-backup"}, consumes={"secrets.broker": False}, network="internet",
    scripts={"install": 'command -v fold7 >/dev/null && echo "fold7 backup available; Backup widget in ~/.shortcuts" || { echo "fold7 not on PATH"; exit 1; }',
             "doctor": f'''l=$(timeout 40 {G} bash -lc "fold7-backup list 2>/dev/null | tail -1")
                 [ -n "$l" ] && echo "latest: $l" || {{ echo "could not list backups (network or vault)"; exit 1; }}'''})

# ---- docs hub ----
mod("docs-hub", "Docs hub", "1.0.0", "observability", "guest",
    "The fold7 hub: plans, runbooks, research, state; mirrored to /sdcard/fold7 and served to the Kit app",
    provides={"docs": "file:/home/termux/fold7"}, network="none",
    scripts={"install": 'test -d ~/fold7/.git && echo "hub at ~/fold7" || { echo "hub missing"; exit 1; }',
             "doctor": '''n=$(git -C ~/fold7 status --porcelain 2>/dev/null | wc -l); d=$(find ~/fold7 -name "*.md" -not -path "*/site/*" -not -path "*/.git/*" | wc -l)
                 echo "$d documents · $n uncommitted changes"'''})
print("generated")

# ---- Open actions (2026-11-17): how to reach each module's UI from the Kit app ----
T = "/data/data/com.termux/files/home"
def gx(cmd):  # run a command in the Ubuntu guest from a Termux session
    return f"{G} bash -lc '{cmd}'"
OPENS = {
    "t3-code": [("Connect the T3 app to this phone", "script", "pair", ""),
                ("Add my projects to T3", "script", "projects", ""),
                ("Open T3 app", "app", "com.t3tools.t3code", "com.t3tools.t3code"),
                ("Open web UI", "url", "http://127.0.0.1:4787", ""),
                ("Server console", "termux", "tmux attach -t t3", "")],
    "happy": [("Open Happy app", "app", "com.ex3ndr.happy", "com.ex3ndr.happy"),
              ("Sign in (terminal)", "termux", gx("happy auth login"), ""),
              ("New Happy Claude session", "termux", gx("cd /home/termux/code && happy claude"), "")],
    "remote-control": [("Open Claude app", "app", "com.anthropic.claude", "com.anthropic.claude"),
                       ("Server console", "termux", "tmux attach -t rc", "")],
    "claude-code": [("New Claude session", "termux", f"bash {T}/.shortcuts/claude", ""),
                    ("Attach to tmux main", "termux", "tmux new -As main", "")],
    "opencode": [("Open web UI (signs you in)", "script", "web", ""),
                 ("Copy server password for T3 (hidden)", "script", "password", ""),
                 ("OpenCode in a terminal", "termux", gx("cd /home/termux/code && opencode"), ""),
                 ("Server console", "termux", "tmux attach -t opencode", "")],
    "code-server": [("Open VS Code", "url", "http://127.0.0.1:8080/?folder=/home/termux/code", "")],
    "comfyui": [("Open ComfyUI", "url", "http://127.0.0.1:8188", "")],
    "gpu-image": [("Open image UI", "url", "http://127.0.0.1:1234", "")],
    "desktop-x11": [("Open Termux:X11", "app", "com.termux.x11", "")],
    "cursor-desktop": [("Open Termux:X11", "app", "com.termux.x11", "")],
    "remote-access": [("Open Windows App (localhost:3389)", "app", "com.microsoft.rdc.androidx", "com.microsoft.rdc.androidx"),
                      ("Open Moonlight", "app", "com.limelight", "com.limelight"),
                      ("SSH to laptop", "termux", gx("fold7-remote ssh"), ""),
                      ("SSH to desktop", "termux", gx("fold7-remote dssh"), "")],
    "npu-image": [("Open SDXL-NPU", "app", "com.sdxlnpu.app", "")],
    "docs-hub": [("Open in Obsidian", "app", "md.obsidian", "md.obsidian")],
    "backup": [("Run a full backup (terminal)", "termux", f"bash {T}/.shortcuts/Backup", "")],
    "ttyd": [("Attach to tmux main", "termux", "tmux new -As main", "")],
    "sshd": [("Termux shell", "termux", "bash -l", "")],
    "dev-tools": [("Neovim in ~/code", "termux", gx("cd /home/termux/code && nvim"), ""),
                  ("Ubuntu shell", "termux", gx("cd /root && exec bash -l"), "")],
}
for cli, cmd in {"codex": "codex", "gemini": "gemini", "cursor-agent": "agent", "copilot": "copilot",
                 "aider": "aider", "antigravity": "agy", "muse-code": "muse"}.items():
    OPENS[cli] = [(f"Run {cmd} in ~/code", "termux", gx(f"cd /home/termux/code && {cmd}"), "")]

def toml_str(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'

for mid, entries in OPENS.items():
    p = os.path.join(ROOT, mid, "module.toml")
    s = open(p).read()
    if "[[open]]" in s:
        s = s[:s.index("# open actions")] if "# open actions" in s else s[:s.index("[[open]]")]
    s = s.rstrip("\n") + "\n\n# open actions (generated by tools/gen_modules.py)\n"
    for label, kind, target, store in entries:
        s += f"[[open]]\nlabel = {toml_str(label)}\nkind = \"{kind}\"\ntarget = {toml_str(target)}\n"
        if store: s += f"store = \"{store}\"\n"
        s += "\n"
    open(p, "w").write(s)

# OpenCode's web UI needs a one-time sign-in link: fold7-opencode makes it and opens the browser.
p = os.path.join(ROOT, "opencode", "open")
open(p, "w").write(f'''#!/bin/bash
# Open OpenCode's web UI signed in: starts the server if needed, then fold7-opencode opens a one-time link.
bash "$KIT_MODULE_DIR/start" >/dev/null 2>&1
case "${{1:-web}}" in
  web) {G} /usr/local/bin/fold7-opencode >/dev/null 2>&1 && echo "opened OpenCode in the browser" || {{ echo "could not open OpenCode"; exit 1; }} ;;
  password)
    # For T3: Settings > Providers > OpenCode > Server URL http://127.0.0.1:4096 + this password.
    pw=$({G} python3 -c 'import json; print(json.load(open("/root/.config/opencode/service.json"))["password"])' 2>/dev/null)
    [ -n "$pw" ] || {{ echo "no password in OpenCode service.json"; exit 1; }}
    echo "OpenCode password copied (hidden, clears in 2 min). In T3: Providers > OpenCode > Server URL http://127.0.0.1:4096, paste password."
    echo "KIT_COPY=$pw"
    echo "KIT_OPEN_APP=com.t3tools.t3code" ;;
esac
''')
os.chmod(p, 0o755)
print("open actions written")

# T3 setup from the Kit app: pairing (one-time link handed straight to the T3 app) and projects.
p = os.path.join(ROOT, "t3-code", "open")
open(p, "w").write(f'''#!/bin/bash
# kit open actions for T3 Code. Never prints a pairing token: the app link goes out only on a
# KIT_OPEN_URL= line, which the daemon strips from logs and visible output (see splitOpenURL).
G="{G}"
up() {{ [ "$(curl -s -o /dev/null -m 3 -w '%{{http_code}}' http://127.0.0.1:4787/)" = 200 ]; }}
case "${{1:-pair}}" in
  pair)
    up || bash "$KIT_MODULE_DIR/start" >/dev/null 2>&1 || {{ echo "T3 server did not start"; exit 1; }}
    out=$($G bash -lc "t3 pair --ttl 5m --label 'Kit: this phone'" 2>&1)
    # The mobile app has no t3code://pair route (desktop only); it takes the pairing URL in Add environment.
    url=$(printf '%s\\n' "$out" | sed -n 's/^Pairing URL: //p' | head -1)
    unset out
    [ -n "$url" ] || {{ echo "t3 pair did not return a pairing URL"; exit 1; }}
    echo "Pairing link copied (hidden, single use, 5 minutes). In T3: Add environment, paste."
    echo "KIT_COPY=$url"
    echo "KIT_OPEN_APP=com.t3tools.t3code" ;;
  projects)
    up || bash "$KIT_MODULE_DIR/start" >/dev/null 2>&1
    $G bash -lc '
      added=0; skipped=0
      for d in /home/termux/fold7 /home/termux/code/*/ /root/projects/*/; do
        d=${{d%/}}; [ -d "$d/.git" ] || continue
        if t3 project add "$d" --title "$(basename "$d")" >/dev/null 2>&1; then added=$((added+1)); else skipped=$((skipped+1)); fi
      done
      t3 project remove b1b01182-ebeb-4cce-9ae4-546868c4810e >/dev/null 2>&1 && echo "removed the trial project t3-scratch"
      echo "T3 projects: $added added, $skipped already there or skipped"' ;;
  *) echo "unknown T3 action $1"; exit 1 ;;
esac
''')
os.chmod(p, 0o755)
print("t3 open script written")

# helper: set T3's defaultRuntimeMode in /root/.t3/userdata/settings.json (guest), keeping other keys
open(os.path.join(ROOT, "t3-code", "t3_settings.py"), "w").write("""\"\"\"Apply Kit's T3 settings to /root/.t3/userdata/settings.json (guest), keeping everything else.
usage: t3_settings.py MODE OPENCODE(on|off) CURSOR(on|off) [OPENCODE_URL]
The OpenCode server password is read here from OpenCode's own service.json, so it never passes
through a command line or Kit's logs. T3 moves inline secrets into its secret store when it loads
the file, and Kit only writes while the server is stopped.\"\"\"
import json, os, sys
mode, oc, cu = sys.argv[1], sys.argv[2], sys.argv[3]
url = sys.argv[4] if len(sys.argv) > 4 else "http://127.0.0.1:4096"
if mode not in ("approval-required", "auto-accept-edits", "full-access"):
    sys.exit("unknown runtime mode " + mode)
if oc not in ("on", "off") or cu not in ("on", "off"):
    sys.exit("opencode and cursor must be on|off")
p = "/root/.t3/userdata/settings.json"
d = json.load(open(p)) if os.path.exists(p) else {}
changed = False
if d.get("defaultRuntimeMode") != mode:
    d["defaultRuntimeMode"] = mode; changed = True
inst = d.setdefault("providerInstances", {})

oc_cur = inst.get("opencode", {})
if oc == "on":
    want = {"driver": "opencode", "enabled": True}
    cfg = dict(oc_cur.get("config") or {})
    cfg["serverUrl"] = url
    if not cfg.get("serverPassword"):  # after the first start T3 keeps it in its secret store
        try:
            cfg["serverPassword"] = json.load(open("/root/.config/opencode/service.json"))["password"]
        except Exception:
            pass
    want["config"] = cfg
    if any(oc_cur.get(k) != v for k, v in want.items()):
        inst["opencode"] = {**oc_cur, **want}; changed = True
elif oc_cur.get("enabled"):
    oc_cur["enabled"] = False; inst["opencode"] = oc_cur; changed = True

cu_cur = inst.get("cursor", {})
if cu == "on":
    want = {"driver": "cursor", "enabled": True}
    if any(cu_cur.get(k) != v for k, v in want.items()):
        inst["cursor"] = {**cu_cur, **want}; changed = True
elif cu_cur.get("enabled"):
    cu_cur["enabled"] = False; inst["cursor"] = cu_cur; changed = True

if changed:
    tmp = p + ".kit"
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as f:
        json.dump(d, f, indent=2)
    os.replace(tmp, p)
print("t3 settings: mode=%s opencode=%s cursor=%s" % (mode, oc, cu))
""")
print("t3 settings helper written")

# ---- per-module config schemas (what each setting means, which values it takes) ----
SCHEMAS = {
    "t3-code": '''["t3.default_runtime_mode"]
type = "choice"
options = ["approval-required", "auto-accept-edits", "full-access"]
option_help = { "approval-required" = "asks you before any change (recommended)", "auto-accept-edits" = "edits files without asking, asks before commands", "full-access" = "no questions; Claude refuses this when running as root" }
help = "How much T3's agents may do without asking. Applied to T3's settings when the server starts."
restart = true

["t3.opencode_provider"]
type = "bool"
help = "Turn on T3's OpenCode provider and point it at the phone's OpenCode server (127.0.0.1:4096). The server password is copied from OpenCode into T3's secret store. Start OpenCode in Services before using it in T3."
restart = true

["t3.cursor_provider"]
type = "bool"
help = "Turn on T3's Cursor provider (providerInstances.cursor). Needs the guest agent / cursor-agent CLI signed in (agent login). No server URL or password."
restart = true

["service.port"]
type = "int"
min = 1024
max = 65535
help = "Port T3 listens on (loopback only)."
restart = true
''',
    "gpu-image": '''["service.model"]
type = "choice"
options_from = "glob:/data/data/com.termux/files/home/ComfyUI/models/checkpoints/*.safetensors"
help = "Checkpoint the GPU server loads. The list is the files in ~/ComfyUI/models/checkpoints."
restart = true

["service.taesd"]
type = "bool"
help = "Use the tiny autoencoder for decoding: about 7 s instead of 88 s, slightly softer detail."
restart = true

["service.port"]
type = "int"
min = 1024
max = 65535
help = "Port for the image web UI and API."
restart = true
''',
    "code-server": '''["service.workspace"]
type = "path"
help = "Folder VS Code opens."
restart = true
''',
}
for mid, body in SCHEMAS.items():
    open(os.path.join(ROOT, mid, "config.schema.toml"), "w").write(body)
print("schemas written")
