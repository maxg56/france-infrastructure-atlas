#!/bin/sh
# Daily pg_dump of the atlas database into /backups, keeping BACKUP_KEEP_DAYS days.
# Runs as the `backup` service of compose.yaml (PGHOST, PGUSER, PGPASSWORD and
# PGDATABASE come from its environment). One backup is taken at start-up.
set -eu

: "${BACKUP_HOUR:=3}"
: "${BACKUP_KEEP_DAYS:=14}"

backup() {
  file="/backups/atlas-$(date -u +%Y%m%dT%H%M%SZ).dump"
  # Custom format: compressed, restorable table by table with pg_restore.
  if pg_dump --format=custom --no-owner --file="$file.partial"; then
    mv "$file.partial" "$file"
    echo "backup: $file ($(du -h "$file" | cut -f1))"
  else
    rm -f "$file.partial"
    echo "backup: pg_dump failed" >&2
    return 1
  fi
  find /backups -name 'atlas-*.dump' -mtime "+$BACKUP_KEEP_DAYS" -print -delete
}

# Seconds until the next BACKUP_HOUR:00 UTC.
until_next_run() {
  now=$(date -u +%s)
  today=$(date -u +%Y-%m-%d)
  next=$(date -u -d "$today $BACKUP_HOUR:00:00" +%s 2>/dev/null || echo $((now + 86400)))
  if [ "$next" -le "$now" ]; then
    next=$((next + 86400))
  fi
  echo $((next - now))
}

backup || true
while true; do
  sleep "$(until_next_run)"
  backup || true
done
