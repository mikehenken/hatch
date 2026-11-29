"""Apply Kit's T3 settings to /root/.t3/userdata/settings.json (guest), keeping everything else.
usage: t3_settings.py MODE OPENCODE(on|off) CURSOR(on|off) [OPENCODE_URL]
The OpenCode server password is read here from OpenCode's own service.json, so it never passes
through a command line or Kit's logs. T3 moves inline secrets into its secret store when it loads
the file, and Kit only writes while the server is stopped."""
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
