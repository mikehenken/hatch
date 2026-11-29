#!/data/data/com.termux/files/usr/bin/bash
# Install the latest Hatch release on this phone from Termux:
#   1. Termux tools  -> pkg deps + ~/.shortcuts + bashrc shortcuts (dev/u/claude)
#   2. kit CLI       -> $PREFIX/bin/kit
#   3. kit core      -> ~/.local/share/kit/core   (modules, defaults, schema)
#   4. kitd service  -> runit service that runs `kit serve` on 127.0.0.1:8765
#   5. Hatch app     -> opens the Android installer (tap Install)
#   6. pair          -> hands the app a token and opens it
#
# Usage:  curl -fsSL https://raw.githubusercontent.com/mikehenken/hatch/main/scripts/install-s22.sh | bash
set -euo pipefail

REPO="mikehenken/hatch"
API="https://api.github.com/repos/$REPO/releases/latest"
CORE="$HOME/.local/share/kit/core"
BIND="--shared-tmp --bind /data/data/com.termux/files/home:/home/termux"

say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
err() { printf '\033[1;31mERR\033[0m %s\n' "$*" >&2; }

command -v curl >/dev/null || { err "curl not found: pkg install curl"; exit 1; }
case "$(uname -m)" in aarch64|arm64) ;; *) err "arm64 phones only; got $(uname -m)"; exit 1 ;; esac

say "Finding latest release of $REPO ..."
tag=$(curl -fsSL "$API" | grep -oE '"tag_name": *"[^"]+"' | head -1 | cut -d'"' -f4)
[ -n "$tag" ] || { err "could not read latest release tag"; exit 1; }
ver="${tag#v}"; base="https://github.com/$REPO/releases/download/$tag"
say "Latest is $tag"

# --- 1. Termux tools ---
say "Installing Termux packages (api, services, tmux, git, openssh, jq, rsync, proot-distro)"
pkg install -y termux-api termux-services tmux git openssh jq rsync proot-distro >/dev/null 2>&1 \
  || err "some packages failed to install (continuing)"

# Termux add-on APPS cannot be installed with pkg — they are separate APKs.
cat <<'NOTE'
    NOTE: install these Termux add-ons from the SAME source as Termux
    (F-Droid or GitHub, never Play Store), then open each once:
      • Termux:API      (device access used by this app)
      • Termux:Widget   (home-screen shortcuts in ~/.shortcuts)
      • Termux:Boot     (start the daemon at boot)
NOTE

# bashrc shortcuts (idempotent, guarded by a marker)
bashrc="$HOME/.bashrc"
if ! grep -qs 'kit/hatch shortcuts' "$bashrc" 2>/dev/null; then
  say "Adding dev/u/claude shortcuts to ~/.bashrc"
  cat >> "$bashrc" <<EOF

# kit/hatch shortcuts (managed by install-s22.sh)
PD_BIND="$BIND"
alias dev="proot-distro login ubuntu \$PD_BIND"
u(){ proot-distro login ubuntu \$PD_BIND -- bash -lc 'cd "\$1" 2>/dev/null; shift; exec "\$@"' _ "/home/termux\${PWD#/data/data/com.termux/files/home}" "\$@"; }
claude(){ proot-distro login ubuntu \$PD_BIND -- bash -lc 'cd "\$1" 2>/dev/null; shift; exec claude "\$@"' _ "/home/termux\${PWD#/data/data/com.termux/files/home}" "\$@"; }
EOF
fi

# Termux:Widget launchers
mkdir -p "$HOME/.shortcuts/tasks"
cat > "$HOME/.shortcuts/dev" <<EOF
#!$PREFIX/bin/bash
proot-distro login ubuntu $BIND
EOF
cat > "$HOME/.shortcuts/kit-status" <<EOF
#!$PREFIX/bin/bash
kit status; echo; read -n1 -p "enter to close"
EOF
chmod +x "$HOME/.shortcuts/dev" "$HOME/.shortcuts/kit-status"

# let the Hatch app revive the daemon via Termux RUN_COMMAND
props="$HOME/.termux/termux.properties"
if ! grep -qs '^allow-external-apps *= *true' "$props" 2>/dev/null; then
  mkdir -p "$HOME/.termux"; echo "allow-external-apps = true" >> "$props"
  say "Enabled allow-external-apps (restart Termux once for it to take effect)"
fi

# --- 2. kit CLI ---
say "Installing kit CLI -> \$PREFIX/bin/kit"
tmp=$(mktemp); curl -fSL --progress-bar "$base/kit-android-arm64" -o "$tmp"; chmod +x "$tmp"; mv "$tmp" "$PREFIX/bin/kit"

# --- 3. kit core ---
say "Deploying kit core -> $CORE"
mkdir -p "$CORE"
curl -fsSL "$base/kit-core.tar.gz" | tar -xz -C "$CORE"
cp "$PREFIX/bin/kit" "$CORE/kit"; chmod +x "$CORE/kit"   # kitd module symlinks here

# --- 4. daemon service ---
say "Installing + starting the kit daemon (kitd on 127.0.0.1:8765)"
kit install kitd || err "kit install kitd reported an issue (continuing)"
kit start kitd   || err "kit start kitd reported an issue (continuing)"
sleep 1; kit status 2>/dev/null | head -4 || true

# --- 5. Hatch app ---
apk="$HOME/hatch-${ver}.apk"
say "Downloading Hatch app -> $apk"
curl -fSL --progress-bar "$base/hatch-${ver}.apk" -o "$apk"
if command -v termux-open >/dev/null; then
  say "Opening the Android installer — tap Install (allow unknown sources if asked)."
  termux-open "$apk"
else
  say "Install Termux:API for auto-open. Open this APK manually: $apk"
fi

# --- 6. pair ---
say "Pairing the app with the daemon"
kit pair 2>/dev/null || say "Run 'kit pair' once the app is installed."

cat <<EOF

$(say "Done.")
  Guest        : kit install ubuntu-guest   (proot Ubuntu that agent modules run in)
  Shell guest  : dev            (new Termux session, run: source ~/.bashrc first)
  Daemon       : kit status  |  logs: \$PREFIX/var/log/sv/kitd/current
  Re-pair app  : kit pair
EOF
