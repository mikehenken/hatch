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
#   Skip the Termux package update/install + add-on apps (already have them):
#     curl -fsSL .../install-s22.sh | UPDATE_TERMUX=0 bash
#     curl -fsSL .../install-s22.sh | bash -s -- update-termux=0
set -euo pipefail

UPDATE_TERMUX="${UPDATE_TERMUX:-1}"
INSTALL_APP="${INSTALL_APP:-1}"
DO_PAIR="${DO_PAIR:-1}"
PAIR_WAIT="${PAIR_WAIT:-25}"   # seconds to wait after opening the APK, before pairing,
                               # so you can tap Install/Update first (pairing foregrounds the app)
for a in "$@"; do case "$a" in
  update-termux=0|--no-termux|--skip-termux) UPDATE_TERMUX=0 ;;
  update-termux=1) UPDATE_TERMUX=1 ;;
  app=0|--no-app) INSTALL_APP=0 ;;
  app=1) INSTALL_APP=1 ;;
  pair=0|--no-pair) DO_PAIR=0 ;;
  pair=1) DO_PAIR=1 ;;
  pair-wait=*) PAIR_WAIT="${a#pair-wait=}" ;;
esac; done
case "$PAIR_WAIT" in ''|*[!0-9]*) PAIR_WAIT=25 ;; esac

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
if [ "$UPDATE_TERMUX" = 0 ]; then
  say "Skipping Termux package update/install and add-on apps (update-termux=0)"
else
say "Updating Termux package lists"
pkg update -y || err "pkg update had issues (continuing)"
say "Installing Termux packages (api, services, tmux, git, openssh, jq, rsync, proot-distro, termux-tools)"
pkg install -y termux-api termux-services termux-tools tmux git openssh jq rsync proot-distro \
  || err "some packages failed to install (continuing)"

# Termux add-on APPS are separate APKs (not pkg): download the F-Droid builds and
# open each so you can tap Install. F-Droid-signed — matches an F-Droid Termux.
say "Installing Termux add-on apps (API, Widget, Boot) from F-Droid"
for p in com.termux.api com.termux.widget com.termux.boot; do
  code=$(curl -fsSL "https://f-droid.org/api/v1/packages/$p" 2>/dev/null \
    | python3 -c "import sys,json;print(json.load(sys.stdin).get('suggestedVersionCode',''))" 2>/dev/null) || code=""
  if [ -z "$code" ]; then err "could not resolve $p version (skipping)"; continue; fi
  apk="$HOME/${p}.apk"
  if curl -fSL --progress-bar "https://f-droid.org/repo/${p}_${code}.apk" -o "$apk"; then
    say "  opening installer for $p"
    command -v termux-open >/dev/null && termux-open "$apk" || echo "    open manually: $apk"
    sleep 2
  else
    err "download failed for $p"
  fi
done
cat <<'NOTE'
    If an add-on install is REJECTED for a signature conflict, your Termux came
    from GitHub, not F-Droid. Get the add-ons from the GitHub releases instead
    (github.com/termux/termux-api | termux-widget | termux-boot), or reinstall
    Termux + all add-ons from one source. After installing, OPEN each add-on once.
NOTE
fi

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
# Claude Code launcher (the app's "New Claude session" open action runs this)
cat > "$HOME/.shortcuts/claude" <<EOF
#!$PREFIX/bin/bash
source ~/.bashrc; cd ~; claude
EOF
chmod +x "$HOME/.shortcuts/dev" "$HOME/.shortcuts/kit-status" "$HOME/.shortcuts/claude"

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
# kitd module symlinks $PREFIX/bin/kit -> <core>/kit; copy via temp+mv so a
# running `kit serve` (which holds core/kit open) doesn't cause ETXTBSY.
cp "$PREFIX/bin/kit" "$CORE/kit.new" && chmod +x "$CORE/kit.new" && mv -f "$CORE/kit.new" "$CORE/kit"

# --- 4. daemon service ---
say "Installing + starting the kit daemon (kitd on 127.0.0.1:8765)"
kit install kitd || err "kit install kitd reported an issue (continuing)"
kit start kitd   || err "kit start kitd reported an issue (continuing)"
sleep 1; kit status 2>/dev/null | head -4 || true

# --- 5. Hatch app ---
# Pairing (kit pair) brings the app to the foreground, which would dismiss
# Android's "Install/Update?" prompt. So after opening the APK we wait
# PAIR_WAIT seconds (configurable) for you to tap Install/Update, then pair.
if [ "$INSTALL_APP" = 0 ]; then
  say "Skipping the Hatch app (app=0). kit + core + daemon are updated."
else
  apk="$HOME/hatch-${ver}.apk"
  say "Downloading Hatch app -> $apk"
  curl -fSL --progress-bar "$base/hatch-${ver}.apk" -o "$apk"
  if command -v termux-open >/dev/null; then
    say "Opening the Android installer — tap Install/Update now (allow unknown sources if asked)."
    termux-open "$apk"
  else
    say "Open this APK manually to install/update: $apk"
  fi
  if [ "$DO_PAIR" = 1 ]; then
    if [ "$PAIR_WAIT" -gt 0 ]; then
      say "Waiting ${PAIR_WAIT}s for the install to finish before pairing (set pair-wait=N, or pair=0 to skip)"
      sleep "$PAIR_WAIT"
    fi
    say "Pairing the app with the daemon"
    kit pair 2>/dev/null || say "Run 'kit pair' once the app is installed."
  else
    say "Skipping pair (pair=0). Run 'kit pair' after the app installs."
  fi
fi

cat <<EOF

$(say "Done.")
  Guest        : kit install ubuntu-guest   (proot Ubuntu that agent modules run in)
  Shell guest  : dev            (new Termux session; run 'source ~/.bashrc' first)
  Daemon       : kit status  |  logs: \$PREFIX/var/log/sv/kitd/current
  Re-pair app  : kit pair

  Flags (curl ... | bash -s -- FLAG, or env VAR):
    update-termux=0   skip Termux pkg update/install + add-on apps
    app=0             skip downloading/opening the Hatch APK
    pair=0            don't auto-pair
    pair-wait=N       seconds to wait after opening the APK before pairing (default 25)
EOF
