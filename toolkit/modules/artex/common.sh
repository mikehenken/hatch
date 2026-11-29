G="proot-distro login ubuntu --shared-tmp --bind /data/data/com.termux/files/home:/home/termux --"
ROOT="$HOME/code/artex/v0.6.0"
ZIP="$ROOT/artex-0.6.0-linux-arm64.zip"
DIR="$ROOT/artex-0.6.0-linux-arm64"
URL="https://github.com/BaaRai/ARTEX/releases/download/v0.6.0/artex-0.6.0-linux-arm64.zip"
CFG="$HOME/.config/kit"
enabled() { grep -qE '^[[:space:]]*artex[[:space:]]*=[[:space:]]*true' "$CFG/kit.toml" 2>/dev/null; }
