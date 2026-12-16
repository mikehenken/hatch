"""Private-network check. Prints one finding per line and exits 1 when the path is broken.

Signals, all readable without root from Termux:
- a tun interface in `ifconfig` means an Android VPN is up;
- the source address the kernel picks for the test host shows whether that traffic enters the VPN
  (WARP hands out 172.16.0.2 / 100.96.x.x; a cellular or Wi-Fi address means it bypasses the VPN);
- a TCP connect to the test host proves the tunnel end to end.
"""
import ipaddress, json, os, socket, subprocess, sys

cfg = json.loads(os.environ.get("KIT_CONFIG_JSON") or "{}")
cidr = str(cfg.get("private_network.cidr") or "").strip()
host = str(cfg.get("private_network.test_host") or "").strip()
ports = [int(p) for p in str(cfg.get("private_network.test_ports") or "22,80,443").split(",") if p.strip().isdigit()]

if not host:
    print("set private_network.test_host (an address inside your tunnel's private CIDR)")
    sys.exit(1)
if cidr:
    try:
        if ipaddress.ip_address(host) not in ipaddress.ip_network(cidr, strict=False):
            print(f"test host {host} is not inside {cidr}")
    except ValueError as e:
        print(f"bad address or CIDR: {e}")
        sys.exit(1)

try:
    ifs = subprocess.run(["ifconfig"], capture_output=True, text=True, timeout=5).stdout
except Exception:
    ifs = ""
names = [l.split(":")[0] for l in ifs.splitlines() if l and not l[0].isspace()]
vpn = [n for n in names if n.startswith("tun")]

try:
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.connect((host, 9))
    src = s.getsockname()[0]
    s.close()
except OSError as e:
    src = ""
    print(f"no route to {host}: {e}")

src_ip = ipaddress.ip_address(src) if src else None
in_vpn = bool(src_ip) and any(src_ip in ipaddress.ip_network(n) for n in ("172.16.0.0/12", "100.64.0.0/10"))

opened = []
for p in ports:
    c = socket.socket()
    c.settimeout(3)
    try:
        c.connect((host, p))
        opened.append(p)
    except OSError:
        pass
    finally:
        c.close()

print(f"VPN: {'up (' + ', '.join(vpn) + ')' if vpn else 'off'}")
print(f"route to {host}: source {src or 'none'}{' (inside the VPN)' if in_vpn else ' (bypasses the VPN)' if src else ''}")
if opened:
    print(f"reachable: {host} answered on port {', '.join(map(str, opened))}")
    sys.exit(0)

print(f"unreachable: {host} did not answer on {', '.join(map(str, ports))}")
if not vpn:
    print("fix: open Cloudflare One Agent, log in to your Zero Trust team, and turn it on")
elif not in_vpn:
    print(f"fix: the device profile's Split Tunnels sends {cidr or host} around the VPN. "
          "Remove 172.16.0.0/12 from the Exclude list, or use Include mode with your CIDR")
else:
    print("fix: the VPN carries the traffic but nothing answered. Check the device profile is 'Gateway with WARP', "
          "Settings > Network > Proxy TCP is on, the tunnel is Healthy, and a service listens on those ports")
sys.exit(1)
