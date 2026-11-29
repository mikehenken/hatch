#!/data/data/com.termux/files/usr/bin/bash
# Install the latest Hatch release on this phone from Termux.
#   - installs the `kit` CLI into $PREFIX/bin
#   - downloads the Hatch APK and opens the Android installer (tap Install)
#
# Usage:  curl -fsSL https://raw.githubusercontent.com/mikehenken/hatch/main/scripts/install-s22.sh | bash
set -euo pipefail

REPO="mikehenken/hatch"
API="https://api.github.com/repos/$REPO/releases/latest"

say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
err() { printf '\033[1;31mERR\033[0m %s\n' "$*" >&2; }

command -v curl >/dev/null || { err "curl not found: pkg install curl"; exit 1; }

arch=$(uname -m)
case "$arch" in
  aarch64|arm64) ;;
  *) err "this installer targets arm64 phones; got '$arch'"; exit 1 ;;
esac

say "Finding latest release of $REPO ..."
tag=$(curl -fsSL "$API" | grep -oE '"tag_name": *"[^"]+"' | head -1 | cut -d'"' -f4)
[ -n "$tag" ] || { err "could not read latest release tag"; exit 1; }
ver="${tag#v}"
base="https://github.com/$REPO/releases/download/$tag"
say "Latest is $tag"

# --- kit CLI ---
say "Installing kit CLI -> \$PREFIX/bin/kit"
tmp=$(mktemp)
curl -fSL --progress-bar "$base/kit-android-arm64" -o "$tmp"
chmod +x "$tmp"
mv "$tmp" "$PREFIX/bin/kit"
say "kit installed:"
kit --help 2>&1 | head -1 || true

# --- Hatch APK ---
apk="$HOME/hatch-${ver}.apk"
say "Downloading Hatch app -> $apk"
curl -fSL --progress-bar "$base/hatch-${ver}.apk" -o "$apk"

if command -v termux-open >/dev/null; then
  say "Opening the Android installer — tap Install (allow unknown sources if asked)."
  termux-open "$apk"
else
  say "Termux:API not installed. Open the APK manually:"
  echo "    $apk"
  echo "  (install the Termux:API add-on for automatic opening)"
fi

say "Done. 'kit --help' for the toolkit; launch Hatch from your app drawer."
