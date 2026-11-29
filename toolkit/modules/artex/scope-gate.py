#!/usr/bin/env python3
"""Loopback gate in front of ARTEX. Empty artex.scope_hosts refuses task create and run.

The upstream UI stays on 127.0.0.1:8797. This process owns 127.0.0.1:8787.
"""
import os
import re
import select
import socket
import socketserver
from http.server import BaseHTTPRequestHandler

UPSTREAM = ("127.0.0.1", 8797)
LISTEN = ("127.0.0.1", 8787)
SCOPE_FILE = os.environ.get(
    "ARTEX_SCOPE_FILE", "/home/termux/.config/kit/features/artex.toml"
)
BLOCKED = (
    re.compile(r"^/api/tasks$"),
    re.compile(r"^/api/tasks/control/batch$"),
    re.compile(r"^/api/tasks/[^/]+/control$"),
    re.compile(r"^/api/tasks/[^/]+/intents/[^/]+/control$"),
    re.compile(r"^/api/tasks/[^/]+/intents/[^/]+/rerun$"),
    re.compile(r"^/api/tasks/[^/]+/intents/rerun-blocked$"),
    re.compile(r"^/api/exploration/findings/[^/]+/retests$"),
    re.compile(r"^/api/task-archives/[^/]+/restore$"),
    re.compile(r"^/api/task-archives/restore/batch$"),
    re.compile(r"^/api/sync/scopesentry/tasks$"),
    re.compile(r"^/api/sync/scopesentry/sync$"),
)


def scope_open():
    try:
        text = open(SCOPE_FILE, encoding="utf-8").read()
    except OSError:
        return False
    match = re.search(r"scope_hosts\s*=\s*\[([^\]]*)\]", text)
    if not match:
        return False
    return re.search(r"[A-Za-z0-9]", match.group(1)) is not None


def _chunked_done(body):
    return body.endswith(b"\r\n0\r\n\r\n") or body == b"0\r\n\r\n"


def _read_response(up):
    buf = b""
    while b"\r\n\r\n" not in buf:
        chunk = up.recv(4096)
        if not chunk:
            return buf
        buf += chunk
    head, rest = buf.split(b"\r\n\r\n", 1)
    lines = head.decode("iso-8859-1", "replace").split("\r\n")
    length = None
    chunked = False
    kept = []
    for i, line in enumerate(lines):
        if i == 0:
            kept.append(line)
            continue
        name, _, val = line.partition(":")
        low = name.lower().strip()
        if low in ("connection", "keep-alive", "proxy-connection"):
            continue
        if low == "content-length":
            try:
                length = int(val.strip())
            except ValueError:
                length = None
        if low == "transfer-encoding" and "chunked" in val.lower():
            chunked = True
        kept.append(line)
    kept.append("Connection: close")
    body = rest
    if chunked:
        while not _chunked_done(body):
            chunk = up.recv(16384)
            if not chunk:
                break
            body += chunk
    elif length is not None:
        while len(body) < length:
            chunk = up.recv(min(16384, length - len(body)))
            if not chunk:
                break
            body += chunk
        body = body[:length]
    else:
        up.settimeout(1)
        try:
            while True:
                chunk = up.recv(16384)
                if not chunk:
                    break
                body += chunk
        except socket.timeout:
            pass
    return ("\r\n".join(kept) + "\r\n\r\n").encode("iso-8859-1", "replace") + body


def refused(method, path):
    if method not in ("POST", "PUT", "PATCH", "DELETE"):
        return False
    if scope_open():
        return False
    bare = path.split("?", 1)[0]
    return any(p.match(bare) for p in BLOCKED)


class Gate(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        return

    def do_GET(self):
        self._handle()

    def do_POST(self):
        self._handle()

    def do_PUT(self):
        self._handle()

    def do_PATCH(self):
        self._handle()

    def do_DELETE(self):
        self._handle()

    def do_HEAD(self):
        self._handle()

    def do_OPTIONS(self):
        self._handle()

    def _handle(self):
        if refused(self.command, self.path):
            body = b'{"error":"artex.scope_hosts is empty; task create and run are refused"}\n'
            self.send_response(403)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(body)
            return
        upgrade = self.headers.get("Upgrade", "")
        if upgrade.lower() == "websocket":
            self._tunnel()
            return
        self._forward()

    def _forward(self):
        # One request, then close. A kept-alive upstream never finishes the
        # first response, so the browser spins forever waiting for the next asset.
        length = int(self.headers.get("Content-Length", "0") or "0")
        payload = self.rfile.read(length) if length else b""
        up = socket.create_connection(UPSTREAM, timeout=10)
        try:
            head = [f"{self.command} {self.path} HTTP/1.1", "Host: 127.0.0.1:8797", "Connection: close"]
            for key, value in self.headers.items():
                if key.lower() in ("host", "proxy-connection", "connection"):
                    continue
                head.append(f"{key}: {value}")
            raw = ("\r\n".join(head) + "\r\n\r\n").encode() + payload
            up.sendall(raw)
            up.settimeout(15)
            self.wfile.write(_read_response(up))
            self.wfile.flush()
        finally:
            up.close()

    def _tunnel(self):
        up = socket.create_connection(UPSTREAM, timeout=10)
        head = [f"{self.command} {self.path} HTTP/1.1"]
        for key, value in self.headers.items():
            if key.lower() == "host":
                head.append("Host: 127.0.0.1:8797")
            else:
                head.append(f"{key}: {value}")
        up.sendall(("\r\n".join(head) + "\r\n\r\n").encode())
        up.settimeout(None)
        self.connection.settimeout(None)
        socks = [self.connection, up]
        try:
            while True:
                readable, _, _ = select.select(socks, [], [], 60)
                if not readable:
                    break
                for src in readable:
                    dst = up if src is self.connection else self.connection
                    data = src.recv(16384)
                    if not data:
                        return
                    dst.sendall(data)
        finally:
            up.close()


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


if __name__ == "__main__":
    with Server(LISTEN, Gate) as httpd:
        httpd.serve_forever()
