#!/bin/bash
# The guest must not create a Postgres cluster. That init hangs under proot.
set -euo pipefail
if pg_isready -h 127.0.0.1 -p 5432 >/dev/null 2>&1; then
  echo "postgres reachable at 127.0.0.1:5432 (Termux)"
  exit 0
fi
echo "postgres is not up on 127.0.0.1:5432. Run modules/artex/termux-postgres.sh in Termux." >&2
exit 1
