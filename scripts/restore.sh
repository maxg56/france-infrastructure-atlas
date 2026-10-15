#!/bin/sh
# Restores a backup taken by backup-loop.sh into the atlas database.
#
#   docker compose stop api worker
#   docker compose exec backup sh /scripts/restore.sh /backups/atlas-<date>.dump
#   docker compose start api worker
#
# The restore drops and recreates every object of the database.
set -eu

file="${1:?usage: restore.sh /backups/atlas-<date>.dump}"
if [ ! -f "$file" ]; then
  echo "restore: $file not found" >&2
  exit 1
fi

echo "restore: $file -> $PGDATABASE on $PGHOST"
pg_restore --clean --if-exists --no-owner --exit-on-error --dbname="$PGDATABASE" "$file"
echo "restore: done"
