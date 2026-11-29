#!/usr/bin/env python3
"""Policy-aware HTTP fetch for ARTEX tasks.

One request per invocation, spaced by ARTEX_RATE (requests per second) through
a state file, with the User-Agent from ARTEX_UA, no redirect following by
default, and one JSON line per request appended to ARTEX_EGRESS_LOG.

Usage:
  fetch.py URL [--method GET] [--header 'K: V'] [--data BODY]
           [--follow] [--body N] [--grep STR] [--impersonate chrome|none]

Output is one "key: value" per line so an agent can read it without a parser.
"""
import argparse, hashlib, json, os, re, sys, time, urllib.parse, urllib.request

LOG = os.environ.get("ARTEX_EGRESS_LOG", "/tmp/artex-egress.jsonl")
STATE = os.environ.get("ARTEX_EGRESS_STATE", "/tmp/artex-egress.state")
UA = os.environ.get("ARTEX_UA", "artex-kit/1.0 (+authorized testing)")
RATE = max(1, int(os.environ.get("ARTEX_RATE", "1") or 1))
TIMEOUT = float(os.environ.get("ARTEX_TIMEOUT", "25"))

def throttle():
    interval = 1.0 / RATE
    try:
        with open(STATE) as f:
            last = float(f.read().strip() or 0)
    except Exception:
        last = 0.0
    wait = interval - (time.time() - last)
    if wait > 0:
        time.sleep(wait)
    try:
        with open(STATE, "w") as f:
            f.write("%.3f" % time.time())
    except Exception:
        pass

def do_curl_cffi(method, url, headers, data, follow, impersonate):
    from curl_cffi import requests as creq
    kw = {"headers": headers, "timeout": TIMEOUT, "allow_redirects": follow}
    if impersonate and impersonate != "none":
        kw["impersonate"] = impersonate
    if data is not None:
        kw["data"] = data
    r = creq.request(method, url, **kw)
    return r.status_code, dict(r.headers), r.content, r.text

def do_urllib(method, url, headers, data, follow):
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, hdrs, newurl):
            return None
    handlers = [urllib.request.HTTPRedirectHandler()] if follow else [NoRedirect]
    op = urllib.request.build_opener(*handlers)
    req = urllib.request.Request(url, data=(data.encode() if isinstance(data, str) else data),
                                 method=method, headers=headers)
    try:
        with op.open(req, timeout=TIMEOUT) as r:
            body = r.read()
            return r.status, dict(r.headers), body, body.decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        body = e.read()
        return e.code, dict(e.headers), body, body.decode("utf-8", "replace")

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("url")
    ap.add_argument("--method", default="GET")
    ap.add_argument("--header", action="append", default=[])
    ap.add_argument("--data")
    ap.add_argument("--follow", action="store_true")
    ap.add_argument("--body", type=int, default=0)
    ap.add_argument("--grep", default="")
    ap.add_argument("--impersonate", default="chrome")
    a = ap.parse_args()

    headers = {"User-Agent": UA, "Accept-Language": "en-US,en;q=0.9"}
    for h in a.header:
        if ":" in h:
            k, v = h.split(":", 1)
            headers[k.strip()] = v.strip()

    throttle()
    started = time.time()
    try:
        status, hdrs, raw, text = do_curl_cffi(a.method.upper(), a.url, headers, a.data, a.follow, a.impersonate)
    except ImportError:
        status, hdrs, raw, text = do_urllib(a.method.upper(), a.url, headers, a.data, a.follow)

    loc = hdrs.get("Location") or hdrs.get("location") or ""
    low = text.lower()
    title = re.search(r"<title>([^<]*)", text)
    print("url:", a.url)
    print("status:", status)
    print("location:", loc or None)
    print("bytes:", len(raw))
    print("type:", (hdrs.get("Content-Type") or hdrs.get("content-type") or "").split(";")[0])
    print("title:", title.group(1).strip() if title else None)
    print("challenge:", 'name="solution"' in text, "block:", "blocked by network security" in low)
    if a.body:
        print("body:", text[:a.body].replace("\n", " "))
    if a.grep:
        i = text.find(a.grep)
        print("grep:", a.grep, "found:", i >= 0)
        if i >= 0:
            print("grep_ctx:", text[max(0, i - 80):i + 80].replace("\n", " "))

    rec = {"ts": time.strftime("%Y-%m-%dT%H:%M:%S%z"), "method": a.method.upper(),
           "url": a.url, "status": status, "bytes": len(raw), "location": loc,
           "sha256": hashlib.sha256(raw).hexdigest()[:16],
           "ms": int((time.time() - started) * 1000)}
    try:
        with open(LOG, "a") as f:
            f.write(json.dumps(rec) + "\n")
    except Exception:
        pass

if __name__ == "__main__":
    main()
