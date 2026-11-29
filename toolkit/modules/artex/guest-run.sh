#!/bin/bash
# Inside the guest, with ARTEX_POSTGRES_PASSWORD set. Does not print it.
# ARTEX itself listens on 8797. scope-gate.py owns 8787 and refuses task
# create/run while artex.scope_hosts is empty. Turning security.artex off
# stops both processes.
set -euo pipefail
mod=$(cd "$(dirname "$0")" && pwd)
cd /home/termux/code/artex/v0.6.0/artex-0.6.0-linux-arm64
pw="$ARTEX_POSTGRES_PASSWORD"
export ARTEX_PG_DSN="postgres://artex:${pw}@127.0.0.1:5432/artex?sslmode=disable"
unset pw ARTEX_POSTGRES_PASSWORD
# Cloud keys stay in the process environment. They are not written to config.json.
feat=/home/termux/.config/kit/features/artex.toml
llm=$(awk -F'"' '/llm_default/ {print $2; exit}' "$feat" 2>/dev/null || true)
llm=${llm:-cloud}
if [ "$llm" = "local" ]; then
  unset ANTHROPIC_API_KEY OPENAI_API_KEY GEMINI_API_KEY
  export ARTEX_LLM_PROVIDER=ollama
  export ARTEX_LLM_BASE_URL="http://127.0.0.1:11434/v1"
elif [ -n "${ANTHROPIC_API_KEY:-}" ]; then
  unset OPENAI_API_KEY GEMINI_API_KEY
  export ARTEX_LLM_PROVIDER=anthropic
elif [ -n "${OPENAI_API_KEY:-}" ]; then
  unset GEMINI_API_KEY
  export ARTEX_LLM_PROVIDER=openai
elif [ -n "${GEMINI_API_KEY:-}" ]; then
  export OPENAI_API_KEY="$GEMINI_API_KEY"
  unset GEMINI_API_KEY
  export ARTEX_LLM_PROVIDER=openai
  export ARTEX_LLM_BASE_URL="https://generativelanguage.googleapis.com/v1beta/openai"
  export ARTEX_LLM_MODEL="gemini-2.5-flash"
fi
if [ ! -f config.json ]; then
  cat > config.json <<'EOF'
{"database":{"host":"127.0.0.1","port":5432,"user":"artex","dbname":"artex","sslmode":"disable"},"skill_dir":"/home/termux/code/artex/v0.6.0/artex-0.6.0-linux-arm64/skills"}
EOF
  chmod 600 config.json
fi
cfg=/home/termux/.config/kit/kit.toml
switch_on() { grep -qE '^[[:space:]]*artex[[:space:]]*=[[:space:]]*true' "$cfg" 2>/dev/null; }
if ! switch_on; then
  echo "security.artex is off"
  exit 0
fi
proxy=$(awk -F'=' '/^[[:space:]]*proxy_port[[:space:]]*=/ {gsub(/[[:space:]]/,"",$2); print $2; exit}' "$feat" 2>/dev/null || true)
proxy=${proxy:-8798}
./artex -addr 127.0.0.1:8797 -proxy "127.0.0.1:${proxy}" &
app_pid=$!
python3 "$mod/scope-gate.py" &
gate_pid=$!
cleanup() {
  kill "$app_pid" "$gate_pid" 2>/dev/null || true
  wait "$app_pid" "$gate_pid" 2>/dev/null || true
}
trap cleanup EXIT INT TERM HUP
while true; do
  if ! switch_on; then
    echo "security.artex turned off; stopped"
    exit 0
  fi
  if ! kill -0 "$app_pid" 2>/dev/null; then
    echo "artex exited"
    exit 1
  fi
  if ! kill -0 "$gate_pid" 2>/dev/null; then
    echo "scope gate exited"
    exit 1
  fi
  sleep 2
done
