#!/usr/bin/env python3
"""Create (or find) Cloudflare Tunnel + Access for kit Remote MCP. Idempotent.

Requires a Cloudflare account with Tunnel + Access (Zero Trust). Config comes from
kit feature file ~/.config/kit/features/remote-mcp.toml (and main kit.toml [remote]).
Secrets (never printed): CLOUDFLARE_TUNNEL_TOKEN, account id
(CLOUDFLARE_ACCOUNT_ID_PERSONAL or CLOUDFLARE_ACCOUNT_ID), and the Access service
token halves for the client (set in the vault after creating the token in the dashboard
if the API token cannot create service tokens).

Usage: cf_setup.py [up|token|access|status]
"""
import json, os, sys, tomllib, urllib.request
from pathlib import Path

KIT_CFG = Path(os.environ.get("KIT_CONFIG", str(Path.home() / ".config/kit")))
if str(Path.home()) == "/root" and Path("/home/termux/.config/kit").is_dir():
    KIT_CFG = Path("/home/termux/.config/kit")


def load_remote():
    d = {
        "hostname": "",
        "zone": "",
        "tunnel_name": "kit-mcp",
        "access_app_name": "kit remote MCP",
        "service_token_name": "kit-remote",
        "origin": "http://127.0.0.1:8766",
    }
    for rel in ("defaults from module skipped",):
        _ = rel
    for path in (KIT_CFG / "kit.toml", KIT_CFG / "features" / "remote-mcp.toml"):
        if not path.is_file():
            continue
        with path.open("rb") as f:
            data = tomllib.load(f)
        remote = data.get("remote") or {}
        for k in d:
            if remote.get(k):
                d[k] = str(remote[k]).strip()
    for envk, key in (
        ("REMOTE_HOSTNAME", "hostname"),
        ("REMOTE_ZONE", "zone"),
        ("REMOTE_TUNNEL_NAME", "tunnel_name"),
        ("REMOTE_ACCESS_APP_NAME", "access_app_name"),
        ("REMOTE_SERVICE_TOKEN_NAME", "service_token_name"),
        ("REMOTE_ORIGIN", "origin"),
    ):
        if os.environ.get(envk):
            d[key] = os.environ[envk].strip()
    return d


def account_and_token():
    tok = os.environ.get("CLOUDFLARE_TUNNEL_TOKEN") or os.environ.get("CLOUDFLARE_API_TOKEN")
    acc = (
        os.environ.get("CLOUDFLARE_ACCOUNT_ID_PERSONAL")
        or os.environ.get("CLOUDFLARE_ACCOUNT_ID")
        or ""
    )
    if not tok or not acc:
        sys.exit("need CLOUDFLARE_TUNNEL_TOKEN (or CLOUDFLARE_API_TOKEN) and CLOUDFLARE_ACCOUNT_ID[_PERSONAL] in the environment")
    return acc, tok


def api(method, path, body=None):
    _, tok = account_and_token()
    req = urllib.request.Request(
        "https://api.cloudflare.com/client/v4" + path,
        method=method,
        data=json.dumps(body).encode() if body is not None else None,
        headers={"Authorization": "Bearer " + tok, "Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            d = json.load(r)
    except urllib.error.HTTPError as e:
        d = json.load(e)
    if not d.get("success"):
        sys.exit(f"{method} {path.split('?')[0]}: {d.get('errors') or d}")
    return d["result"]


def tunnel(cfg):
    acc, _ = account_and_token()
    found = [t for t in api("GET", f"/accounts/{acc}/cfd_tunnel?name={cfg['tunnel_name']}&is_deleted=false")]
    return found[0] if found else None


def up():
    cfg = load_remote()
    if not cfg["hostname"] or not cfg["zone"]:
        sys.exit(
            "set remote.hostname and remote.zone in ~/.config/kit/features/remote-mcp.toml "
            "(Remote MCP needs Cloudflare Tunnel + Access on your account)"
        )
    acc, _ = account_and_token()
    t = tunnel(cfg) or api("POST", f"/accounts/{acc}/cfd_tunnel", {"name": cfg["tunnel_name"], "config_src": "cloudflare"})
    tid = t["id"]
    api(
        "PUT",
        f"/accounts/{acc}/cfd_tunnel/{tid}/configurations",
        {
            "config": {
                "ingress": [
                    {"hostname": cfg["hostname"], "service": cfg["origin"], "path": "^/mcp$"},
                    {"service": "http_status:404"},
                ]
            }
        },
    )
    print("tunnel", cfg["tunnel_name"], tid)

    zid = api("GET", f"/zones?name={cfg['zone']}")[0]["id"]
    target = f"{tid}.cfargotunnel.com"
    recs = api("GET", f"/zones/{zid}/dns_records?name={cfg['hostname']}")
    rec = {"type": "CNAME", "name": cfg["hostname"], "content": target, "proxied": True, "comment": "kit remote MCP"}
    if recs:
        api("PUT", f"/zones/{zid}/dns_records/{recs[0]['id']}", rec)
    else:
        api("POST", f"/zones/{zid}/dns_records", rec)
    print("dns", cfg["hostname"], "->", target)

    toks = [s for s in api("GET", f"/accounts/{acc}/access/service_tokens") if s["name"] == cfg["service_token_name"]]
    if not toks:
        sys.exit(
            f"Access service token '{cfg['service_token_name']}' not found. Create it in Zero Trust > Access > Service credentials,\n"
            "store both halves in the secrets vault, then run again."
        )
    st_id = toks[0]["id"]
    print("service token", cfg["service_token_name"], st_id)

    host = cfg["hostname"]
    apps = [a for a in api("GET", f"/accounts/{acc}/access/apps") if a.get("domain") == host]
    app = {
        "name": cfg["access_app_name"],
        "type": "self_hosted",
        "domain": host,
        "session_duration": "24h",
        "app_launcher_visible": False,
        "service_auth_401_redirect": True,
        "policies": [
            {
                "name": "service token only",
                "decision": "non_identity",
                "precedence": 1,
                "include": [{"service_token": {"token_id": st_id}}],
            }
        ],
    }
    if apps:
        api("PUT", f"/accounts/{acc}/access/apps/{apps[0]['id']}", app)
        print("access app updated", apps[0]["id"])
    else:
        a = api("POST", f"/accounts/{acc}/access/apps", app)
        print("access app created", a["id"])


if __name__ == "__main__":
    cmd = sys.argv[1] if len(sys.argv) > 1 else "status"
    cfg = load_remote()
    if cmd == "up":
        up()
    elif cmd == "token":
        t = tunnel(cfg) or sys.exit("tunnel missing: run cf_setup.py up")
        acc, _ = account_and_token()
        sys.stdout.write(api("GET", f"/accounts/{acc}/cfd_tunnel/{t['id']}/token"))
    elif cmd == "access":
        if not cfg["hostname"]:
            sys.exit(1)
        acc, _ = account_and_token()
        sys.exit(0 if [a for a in api("GET", f"/accounts/{acc}/access/apps") if a.get("domain") == cfg["hostname"]] else 1)
    else:
        t = tunnel(cfg)
        print("tunnel", t["id"], t.get("status")) if t else print("no tunnel yet")
        print("hostname", cfg["hostname"] or "(unset)")
