#!/bin/bash
# PostgreSQL for ARTEX. Run in Termux. Never run initdb inside the Ubuntu guest.
set -euo pipefail
if [ -z "${PREFIX:-}" ] && [ -d /data/data/com.termux/files/usr ]; then
  export PREFIX=/data/data/com.termux/files/usr
  export PATH="$PREFIX/bin:$PATH"
fi
if [ -z "${PREFIX:-}" ] || ! command -v initdb >/dev/null 2>&1; then
  echo "termux-postgres.sh must run in Termux (prefix missing)" >&2
  exit 1
fi
PGDATA="$PREFIX/var/lib/postgresql"
if [ ! -f "$PGDATA/PG_VERSION" ]; then
  mkdir -p "$PGDATA"
  initdb -D "$PGDATA" --locale=C --encoding=UTF8
fi
# Guest /tmp is this same PREFIX/tmp. A wipe there deletes the socket while
# postmaster keeps running, and the next start then refuses. Keep it elsewhere.
sockdir="${ARTEX_PG_SOCKET:-$PREFIX/var/run/postgresql}"
mkdir -p "$sockdir"
cat > "$PGDATA/fold7.conf" <<EOF
listen_addresses = '127.0.0.1'
port = 5432
max_connections = 20
shared_buffers = 16MB
dynamic_shared_memory_type = mmap
unix_socket_directories = '${sockdir}'
EOF
if ! grep -q "include_if_exists = 'fold7.conf'" "$PGDATA/postgresql.conf"; then
  printf "\ninclude_if_exists = 'fold7.conf'\n" >> "$PGDATA/postgresql.conf"
fi
cat > "$PGDATA/pg_hba.conf" <<'EOF'
# Unix socket stays inside Termux. TCP requires the artex password.
local   all   all                     trust
host    artex artex   127.0.0.1/32    scram-sha-256
host    all   all     127.0.0.1/32    reject
host    all   all     ::1/128         reject
EOF
chmod 600 "$PGDATA/pg_hba.conf" "$PGDATA/postgresql.conf" "$PGDATA/fold7.conf"
sock="$sockdir"
if pg_isready -h "$sock" -p 5432 >/dev/null 2>&1; then
  # Already serving. pg_ctl refuses to run as root, so reachability is the test.
  :
elif [ "$(id -u)" = 0 ] && [ -x "$PREFIX/bin/sv" ]; then
  echo "postgres is down; restarting the supervised service"
  SVDIR="$PREFIX/var/service" "$PREFIX/bin/sv" restart postgres >/dev/null
  for _ in $(seq 1 20); do pg_isready -h "$sock" -p 5432 >/dev/null 2>&1 && break; sleep 1; done
else
  # A postmaster can still be up after its socket directory was removed.
  # pg_ctl start then refuses; restart recreates the socket.
  if [ -f "$PGDATA/postmaster.pid" ] && kill -0 "$(head -n 1 "$PGDATA/postmaster.pid")" 2>/dev/null; then
    pg_ctl -D "$PGDATA" -l "$PGDATA/server.log" -w -t 30 restart
  else
    pg_ctl -D "$PGDATA" -l "$PGDATA/server.log" -w -t 30 start
  fi
fi
# The caller may be root, which has no Postgres role. Find the cluster owner.
super=""
for u in "${ARTEX_PG_SUPERUSER:-}" u0_a557 postgres; do
  [ -n "$u" ] || continue
  if psql -h "$sock" -U "$u" -d postgres -Atc 'select 1' >/dev/null 2>&1; then super="$u"; break; fi
done
psql_super() {
  if [ -n "$super" ]; then psql -h "$sock" -U "$super" -d postgres -v ON_ERROR_STOP=1 "$@"
  else psql -h "$sock" -d postgres -v ON_ERROR_STOP=1 "$@"; fi
}
psql_super -tc "SELECT 1 FROM pg_roles WHERE rolname='artex'" | grep -q 1 \
  || psql_super -c "CREATE ROLE artex LOGIN"
psql_super -tc "SELECT 1 FROM pg_database WHERE datname='artex'" | grep -q 1 \
  || psql_super -c "CREATE DATABASE artex OWNER artex"
echo "termux postgres up (shared_buffers 16MB, database artex, loopback only)"
