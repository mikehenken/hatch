G="proot-distro login ubuntu --shared-tmp --bind /data/data/com.termux/files/home:/home/termux --"
GDIR="${KIT_MODULE_DIR:-$(cd "$(dirname "$0")" && pwd)}"
GDIR="/home/termux${GDIR#/data/data/com.termux/files/home}"
CF="fold7-secrets exec CLOUDFLARE_TUNNEL_TOKEN CLOUDFLARE_ACCOUNT_ID_PERSONAL CLOUDFLARE_ACCOUNT_ID --"
LOG="$HOME/.local/state/kit"
KIT_CFG="${KIT_CONFIG:-$HOME/.config/kit}"
# hostname from feature config (required for public URL checks)
remote_host() {
  awk -F'=' '/^[[:space:]]*hostname[[:space:]]*=/ {gsub(/[" ]/,"",$2); print $2; exit}' \
    "$KIT_CFG/features/remote-mcp.toml" 2>/dev/null
}
enabled() { curl -s -m 3 -H "Authorization: Bearer $(cat "$HOME/.config/kit/token")" http://127.0.0.1:8765/v1/approvals | grep -q "\"remote_enabled\":true"; }
