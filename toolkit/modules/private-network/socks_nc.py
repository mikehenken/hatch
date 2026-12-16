"""ssh ProxyCommand through the built-in WARP client's SOCKS5 proxy (Termux has no nc -X).
Usage: python3 socks_nc.py PORT HOST DPORT"""
import os, select, socket, sys

port, host, dport = int(sys.argv[1]), sys.argv[2], int(sys.argv[3])
s = socket.create_connection(("127.0.0.1", port), timeout=10)
s.sendall(b"\x05\x01\x00")
if s.recv(2) != b"\x05\x00":
    sys.exit("socks: no-auth refused")
h = host.encode()
s.sendall(b"\x05\x01\x00\x03" + bytes([len(h)]) + h + dport.to_bytes(2, "big"))
r = s.recv(4)
if len(r) < 2 or r[1] != 0:
    sys.exit(f"socks: connect to {host}:{dport} failed (code {r[1] if len(r) > 1 else '?'})")
skip = {1: 4, 4: 16}.get(r[3], None)
s.recv((skip if skip is not None else s.recv(1)[0]) + 2)
s.settimeout(None)
inputs = [s, sys.stdin]
while True:
    rd, _, _ = select.select(inputs, [], [])
    if s in rd:
        d = s.recv(65536)
        if not d:
            break
        os.write(1, d)
    if sys.stdin in rd:
        d = os.read(0, 65536)
        if d:
            s.sendall(d)
        else:
            inputs.remove(sys.stdin)
            try:
                s.shutdown(socket.SHUT_WR)
            except OSError:
                break
