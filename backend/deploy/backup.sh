#!/usr/bin/env bash
# Database backup: a compressed pg_dump in backups/, keeping the last 7.
# Restore:  gunzip -c backups/FILE.sql.gz | sudo docker compose -f docker-compose.prod.yml exec -T postgres psql -U travelbuddy -d travelbuddy
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p backups
f="backups/travelbuddy-$(date +%Y%m%d-%H%M%S).sql.gz"
sudo docker compose -f docker-compose.prod.yml exec -T postgres \
  pg_dump -U travelbuddy -d travelbuddy --clean --if-exists < /dev/null | gzip > "$f"
ls -1t backups/travelbuddy-*.sql.gz | tail -n +8 | xargs -r rm -f
echo "$(date -Is) backup written: $f ($(du -h "$f" | cut -f1))"
