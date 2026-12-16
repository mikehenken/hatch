# Shared paths for the private-network module (runs on the Termux host).
USQUE="${PREFIX:-/data/data/com.termux/files/usr}/bin/usque"
USQUE_CFG="$HOME/.config/kit/usque.json"
USQUE_LOG="$HOME/.local/state/kit/usque.log"
USQUE_REPO="https://github.com/Diniboy1123/usque.git"
USQUE_COMMIT="671805c"
cfg() { python3 -c 'import json,os,sys; print(json.loads(os.environ.get("KIT_CONFIG_JSON") or "{}").get(sys.argv[1],"") or sys.argv[2])' "$1" "${2:-}"; }
G="proot-distro login ubuntu --shared-tmp --bind /data/data/com.termux/files/home:/home/termux --"
