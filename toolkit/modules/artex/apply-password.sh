#!/bin/bash
# Runs in the Ubuntu guest. ARTEX_POSTGRES_PASSWORD is already in the environment.
# Writes a short SQL file, applies it through the Termux socket, then deletes the file.
set -euo pipefail
if [ -z "${ARTEX_POSTGRES_PASSWORD:-}" ]; then
  echo "ARTEX_POSTGRES_PASSWORD is not set" >&2
  exit 1
fi
umask 077
dir=/home/termux/.config/kit
sql="$dir/artex-pg.sql"
host_sql=/data/data/com.termux/files/home/.config/kit/artex-pg.sql
mkdir -p "$dir"
chmod 700 "$dir"
trap 'rm -f "$sql"' EXIT
esc=$(printf '%s' "$ARTEX_POSTGRES_PASSWORD" | sed "s/'/''/g")
printf "ALTER ROLE artex WITH LOGIN PASSWORD '%s';\n" "$esc" > "$sql"
unset esc ARTEX_POSTGRES_PASSWORD
chmod 600 "$sql"
# Socket is not under PREFIX/tmp: that directory is the guest /tmp and gets wiped.
tx "psql -h /data/data/com.termux/files/usr/var/run/postgresql -d postgres -v ON_ERROR_STOP=1 -f $(printf '%q' "$host_sql") >/dev/null && rm -f $(printf '%q' "$host_sql")"
echo "artex role password updated from the vault"
