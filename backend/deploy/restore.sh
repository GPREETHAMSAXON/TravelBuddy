#!/usr/bin/env bash
# Restores a backup INTO THE LIVE DATABASE, replacing what is there now.
#   ./restore.sh backups/travelbuddy-YYYYMMDD-HHMMSS.sql.gz
# It takes a fresh backup first, so this can itself be undone.
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
f="${1:-}"
[ -n "$f" ] && [ -f "$f" ] || die "Usage: ./restore.sh backups/FILE.sql.gz   (files: ls backups/)"
gzip -t "$f" || die "$f is damaged"
echo "This replaces the live database with $f."
read -r -p "Type RESTORE to go ahead: " answer
[ "$answer" = "RESTORE" ] || die "Stopped; nothing changed."
say "Backing up the current database first"
./backup.sh
dc() { sudo docker compose -f docker-compose.prod.yml "$@"; }
say "Restoring $f"
dc stop api ai >/dev/null
gunzip -c "$f" | dc exec -T postgres psql -q -v ON_ERROR_STOP=1 -U travelbuddy -d travelbuddy >/dev/null
dc up -d api ai >/dev/null
for _ in $(seq 1 30); do
  curl -fsS "https://$(getval API_HOST)/v1/ready" >/dev/null 2>&1 && { ok "Restored and the API is ready"; exit 0; }
  sleep 2
done
die "Restored, but the API is not ready yet: sudo docker compose -f docker-compose.prod.yml logs --tail 50 api"
