#!/usr/bin/env bash
# Default: facts-file check against a temp state directory. No phone, no One UI.
# --live: `kit profile check` on the phone's real facts (default paths), then the
# same install/doc/adopt fixtures in temp dirs. Does not write facts.toml.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

live=0
case "${1:-}" in
  "") ;;
  --live) live=1 ;;
  *)
    echo "usage: tools/e2e.sh [--live]" >&2
    exit 2
    ;;
esac

if [[ -n "${KIT_BIN:-}" ]]; then
  kit=$KIT_BIN
elif [[ -x "$root/kit" ]]; then
  kit=$root/kit
elif [[ -n "${RUNNER_TEMP:-}" && -x "${RUNNER_TEMP}/kit" ]]; then
  kit=${RUNNER_TEMP}/kit
else
  echo "e2e: no kit binary (KIT_BIN, ./kit, or \$RUNNER_TEMP/kit)" >&2
  exit 1
fi

export KIT_CORE=$root

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# Nested tables match `kit probe`: readTOML flattens them to device.model, memory.total_gb, ...
write_facts() {
  local total_gb=$1
  local sku_gb=${2:-}
  {
    echo '[device]'
    echo 'model = "SM-F966U"'
    echo
    echo '[android]'
    echo 'sdk = 37'
    echo
    echo '[soc]'
    echo 'model = "SM8750"'
    echo
    echo '[gpu]'
    echo 'vendor = "adreno"'
    echo
    echo '[memory]'
    echo "total_gb = ${total_gb}"
    if [[ -n "$sku_gb" ]]; then
      echo "sku_gb = ${sku_gb}"
    fi
  } > "$KIT_STATE/facts.toml"
}

use_fixture_dirs() {
  export KIT_LOCAL=$tmp/local
  export KIT_CONFIG=$tmp/config
  export KIT_STATE=$tmp/state
  mkdir -p "$KIT_LOCAL" "$KIT_CONFIG" "$KIT_STATE"
}

fixtures() {
  "$kit" module new e2e-demo --category device
  "$kit" install e2e-demo
  "$kit" doctor e2e-demo
  "$kit" remove e2e-demo

  local notes=$tmp/notes
  mkdir -p "$notes"
  "$kit" config set docs.path "$notes"
  "$kit" doc new "Hello note" --group notes

  local ok=0
  local f
  while IFS= read -r f; do
    if [[ -n "$f" ]] && grep -q 'Hello' "$f"; then
      ok=1
    fi
  done < <(find "$notes" -type f -name '*.md')
  if [[ $ok -ne 1 ]]; then
    echo "e2e: expected a markdown file containing Hello under $notes" >&2
    exit 1
  fi

  local bindir=$tmp/bin
  mkdir -p "$bindir"
  printf '%s\n' '#!/bin/sh' 'exit 0' > "$bindir/fakepg"
  chmod +x "$bindir/fakepg"
  PATH="$bindir:$PATH" "$kit" module adopt "My Postgres" --kind database --bin fakepg

  local out
  if out=$(PATH="$bindir:$PATH" "$kit" module adopt "Missing Tool" --kind service --bin definitely-missing-bin-xyz 2>&1); then
    echo "e2e: adopt of a missing binary succeeded" >&2
    exit 1
  fi
  if [[ "$out" != *"not on this phone"* ]]; then
    echo "e2e: missing-binary adopt did not report \"not on this phone\"" >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi

  # Uninstalled is fine. Empty account and zone must still make doctor fail.
  if out=$("$kit" doctor cloudflare 2>&1); then
    echo "e2e: kit doctor cloudflare exited 0; empty account and zone must fail" >&2
    exit 1
  fi
  local low
  low=$(printf '%s' "$out" | tr '[:upper:]' '[:lower:]')
  if [[ "$low" != *account* || "$low" != *zone* ]]; then
    echo "e2e: kit doctor cloudflare did not fail because account and zone are empty" >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi

  # remove drops the install record; the scaffold remains, but install again so the
  # locked-key write is against a module that is present.
  "$kit" install e2e-demo
  if out=$("$kit" config set security.bind 0.0.0.0 e2e-demo 2>&1); then
    echo "e2e: security.bind on e2e-demo was accepted; the key is locked" >&2
    exit 1
  fi
  if [[ "$out" != *locked* ]]; then
    echo "e2e: expected a locked-key refusal for security.bind" >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi
}

if [[ $live -eq 1 ]]; then
  # Phone facts stay on the default state path. Do not point KIT_STATE at the temp dir.
  env -u KIT_LOCAL -u KIT_CONFIG -u KIT_STATE "$kit" profile check
  use_fixture_dirs
  fixtures
else
  use_fixture_dirs
  write_facts 10.8 12
  "$kit" profile check
  write_facts 8
  if "$kit" profile check >/dev/null 2>&1; then
    echo "e2e: profile check should fail when memory.total_gb is 8 and sku is absent" >&2
    exit 1
  fi
  write_facts 10.8 12
  fixtures
fi
