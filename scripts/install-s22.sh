#!/data/data/com.termux/files/usr/bin/bash
# Install the latest Hatch release on this phone from Termux:
#   1. kit CLI       -> $PREFIX/bin/kit
#   2. kit core      -> ~/.local/share/kit/core   (modules, defaults, schema)
#   3. kitd service  -> runit service that runs `kit serve` on 127.0.0.1:8765
#   4. Hatch app     -> opens the Android installer (tap Install)
#   5. pair          -> hands the app a token and opens it
#
# Usage:  curl -fsSL https://raw.githubusercontent.com/mikehenken/hatch/main/scripts/install-s22.sh | bash
set -euo pipefail

REPO="mikehenken/hatch"
API="https://api.github.com/repos/$REPO/releases/latest"
CORE="$HOME/.local/share/kit/core"

say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
err() { printf '\033[1;31mERR\033[0m %s\n' "$*" >&2; }

command -v curl >/dev/null || { err "curl not found: pkg install curl"; exit 1; }
case "$(uname -m)" in aarch64|arm64) ;; *) err "arm64 phones only; got $(uname -m)"; exit 1 ;; esac

say "Finding latest release of $REPO ..."
tag=$(curl -fsSL "$API" | grep -oE '"tag_name": *"[^"]+"' | head -1 | cut -d'"' -f4)
[ -n "$tag" ] || { err "could not read latest release tag"; exit 1; }
ver="${tag#v}"
base="https://github.com/$REPO/releases/download/$tag"
say "Latest is $tag"

# --- 1. kit CLI ---
say "Installing kit CLI -> \$PREFIX/bin/kit"
tmp=$(mktemp)
curl -fSL --progress-bar "$base/kit-android-arm64" -o "$tmp"
chmod +x "$tmp"
mv "$tmp" "$PREFIX/bin/kit"

# --- 2. kit core (modules + defaults + schema + bundles) ---
say "Deploying kit core -> $CORE"
mkdir -p "$CORE"
curl -fsSL "$base/kit-core.tar.gz" | tar -xz -C "$CORE"
# the kitd module symlinks $PREFIX/bin/kit to <core>/kit, so put the binary there too
cp "$PREFIX/bin/kit" "$CORE/kit"
chmod +x "$CORE/kit"

# --- 3. daemon service ---
say "Installing + starting the kit daemon (kitd on 127.0.0.1:8765)"
kit install kitd || err "kit install kitd reported an issue (continuing)"
kit start kitd   || err "kit start kitd reported an issue (continuing)"
sleep 1
kit status 2>/dev/null | head -4 || true

# let the Hatch app revive the daemon via Termux RUN_COMMAND
props="$HOME/.termux/termux.properties"
if ! grep -qs '^allow-external-apps *= *true' "$props" 2>/dev/null; then
  mkdir -p "$HOME/.termux"
  echo "allow-external-apps = true" >> "$props"
  say "Enabled allow-external-apps (restart Termux once for it to take effect)"
fi

# --- 4. Hatch app ---
apk="$HOME/hatch-${ver}.apk"
say "Downloading Hatch app -> $apk"
curl -fSL --progress-bar "$base/hatch-${ver}.apk" -o "$apk"
if command -v termux-open >/dev/null; then
  say "Opening the Android installer — tap Install (allow unknown sources if asked)."
  termux-open "$apk"
else
  say "Install Termux:API for auto-open. Open this APK manually: $apk"
fi

# --- 5. pair the app with the daemon ---
say "Pairing the app (after you've tapped Install, run 'kit pair' if the app isn't paired)"
kit pair 2>/dev/null || say "Run 'kit pair' once the app is installed."

say "Done. Daemon: 'kit status'  |  re-pair: 'kit pair'  |  logs: \$PREFIX/var/log/sv/kitd/current"
