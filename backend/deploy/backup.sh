#!/usr/bin/env bash
# Database backup: a compressed pg_dump in backups/, keeping the last 14.
# With BACKUP_S3_BUCKET set in .env, each backup is also copied to that
# Amazon S3 bucket (off this server), using the server's IAM role. See
# "Off-server backups" in README.md.
#
# Restore a backup:   ./restore.sh backups/FILE.sql.gz
# Test the latest:    ./restore-test.sh
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
mkdir -p backups
chmod 700 backups
f="backups/travelbuddy-$(date +%Y%m%d-%H%M%S).sql.gz"
sudo docker compose -f docker-compose.prod.yml exec -T postgres \
  pg_dump -U travelbuddy -d travelbuddy --clean --if-exists < /dev/null | gzip > "$f"
gzip -t "$f"
chmod 600 "$f"
# Run by root's cron: give the file to the folder's owner so update.sh and
# restore.sh (run as ubuntu) can read it.
[ "$(id -u)" -eq 0 ] && chown --reference=. "$f" backups
ls -1t backups/travelbuddy-*.sql.gz | tail -n +15 | xargs -r rm -f
echo "$(date -Is) backup written: $f ($(du -h "$f" | cut -f1))"

bucket="$(getval BACKUP_S3_BUCKET 2>/dev/null || true)"
if [ -n "$bucket" ]; then
  region="$(getval BACKUP_S3_REGION 2>/dev/null || true)"
  # --network host: the role's credentials come from the instance metadata
  # service, which EC2 by default answers only one network hop away.
  sudo docker run --rm --network host -v "$PWD/backups:/b:ro" -e AWS_REGION="${region:-ap-south-1}" \
    amazon/aws-cli s3 cp "/b/$(basename "$f")" "s3://$bucket/db/$(basename "$f")" --only-show-errors \
    && echo "$(date -Is) copied off the server to s3://$bucket/db/$(basename "$f")"
fi
