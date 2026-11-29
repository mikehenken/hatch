#!/usr/bin/env python3
# Print how many worker approvals are waiting. Never print the password or the token.
import json
import os
import urllib.request

pw = os.environ.get("ARTEX_ADMIN_PASSWORD", "")
if not pw:
    raise SystemExit(1)
body = json.dumps({"username": "ARTEX", "password": pw}).encode()
req = urllib.request.Request(
    "http://127.0.0.1:8787/api/auth/login",
    data=body,
    headers={"Content-Type": "application/json"},
    method="POST",
)
with urllib.request.urlopen(req, timeout=5) as resp:
    token = json.load(resp)["token"]
req = urllib.request.Request(
    "http://127.0.0.1:8787/api/intercept/pending",
    headers={"Authorization": "Bearer " + token},
)
with urllib.request.urlopen(req, timeout=5) as resp:
    data = json.load(resp)
pending = data.get("pending") if isinstance(data, dict) else data
print(len(pending) if isinstance(pending, list) else 0)
