#!/usr/bin/env bash
# Proves the latest backup can be restored: loads it into a throwaway
# Postgres container (not the live database), checks the tables and row
# counts, then removes the container. Run by cron every Sunday.
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
f="${1:-$(ls -1t backups/travelbuddy-*.sql.gz 2>/dev/null | head -1)}"
[ -n "$f" ] && [ -f "$f" ] || die "No backup found in backups/. Run ./backup.sh first."
# The same image as the live database (it has PostGIS and pgvector).
image="$(sudo docker inspect -f '{{.Config.Image}}' "$(sudo docker compose -f docker-compose.prod.yml ps -q postgres)")"
name="tb-restore-test-$$"
trap 'sudo docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
sudo docker run -d --name "$name" -e POSTGRES_USER=travelbuddy -e POSTGRES_PASSWORD=restoretest \
  -e POSTGRES_DB=travelbuddy "$image" >/dev/null
for _ in $(seq 1 30); do
  sudo docker exec "$name" pg_isready -U travelbuddy -d travelbuddy >/dev/null 2>&1 && break
  sleep 1
done
sleep 2
gunzip -c "$f" | sudo docker exec -i "$name" psql -q -v ON_ERROR_STOP=1 -U travelbuddy -d travelbuddy >/dev/null
q() { sudo docker exec "$name" psql -tA -U travelbuddy -d travelbuddy -c "$1"; }
tables="$(q "SELECT count(*) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema')")"
users="$(q "SELECT count(*) FROM identity.users")"
bookings="$(q "SELECT count(*) FROM booking.bookings")"
version="$(q "SELECT max(version_id) FROM goose_db_version" 2>/dev/null || echo '?')"
[ "$tables" -gt 20 ] || die "Restore of $f looks incomplete: only $tables tables"
echo "$(date -Is) restore test OK: $f -> $tables tables, $users users, $bookings trips, migration $version"
