#!/usr/bin/env bash
# Update the server to the latest code on GitHub and restart.
#
#   cd ~/travelbuddy/backend/deploy && ./update.sh
#
# Pulls main from GitHub (the server's copy is a git clone of the repo with
# only backend/ and content-admin/ checked out), takes a backup, rebuilds and
# restarts. Data (database, photos, certificates) and .env are kept; settings
# added since the first setup are filled in.
# Options: --no-pull  use the code as it is; --no-admin  skip the web builds.
set -euo pipefail
cd "$(dirname "$0")"
C=(sudo docker compose -f docker-compose.prod.yml)
# shellcheck source=lib.sh
. ./lib.sh

if [[ " $* " != *" --no-pull "* ]] && git -C .. rev-parse --git-dir >/dev/null 2>&1; then
  if [ "$(git -C .. config --get core.sparseCheckout || true)" = true ]; then
    git -C ../.. sparse-checkout add content-admin # the admin panel's source
  fi
  before="$(git -C .. rev-parse --short HEAD)"
  git -C .. pull --ff-only --quiet
  after="$(git -C .. rev-parse --short HEAD)"
  if [ "$before" = "$after" ]; then
    echo "Already at $after (no new commits)."
  else
    echo "Updated $before -> $after:"
    git -C .. log --oneline "$before..$after" -- ../backend ../content-admin | head -20
    # This script may have changed: run the new one.
    exec "$0" --no-pull "$@"
  fi
fi
# Files from Windows may lack read bits; fix them, but keep backups,
# reports and .env private (cron writes backups as root).
find .. \( -path ../deploy/backups -o -path ../deploy/incidents -o -path ../deploy/reports -o -name .env -o -name node_modules \) -prune \
  -o -exec chmod a+rX {} + 2>/dev/null || true
if [ -d backups ]; then
  sudo chown -R "$(id -u):$(id -g)" backups
  chmod 700 backups
  find backups -type f -exec chmod 600 {} +
fi

ensure_env
s3_changed="$(write_s3_json)"
if [[ " $* " != *" --no-admin "* ]]; then
  build_frontends
fi
mkdir -p panel-dist web-dist
fetch_website

./backup.sh                       # a fresh backup before every update
"${C[@]}" build
"${C[@]}" up -d                   # runs new migrations, then the new API
if [ -n "$s3_changed" ]; then
  "${C[@]}" restart seaweedfs     # it reads s3.json at start
fi
ensure_buckets
# Caddy keeps the Caddyfile it started with (a pulled file is a new file to
# Docker), so check the new one and restart Caddy when it changed.
caddy_sum="$(sha256sum Caddyfile | cut -c1-16)"
if [ "$(cat .caddyfile.sum 2>/dev/null || true)" != "$caddy_sum" ]; then
  "${C[@]}" restart caddy >/dev/null
  sleep 2
  if "${C[@]}" exec -T caddy caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1; then
    echo "$caddy_sum" > .caddyfile.sum
    echo "Caddy restarted with the new Caddyfile."
  else
    die "The new Caddyfile has an error: ${C[*]} logs --tail 30 caddy"
  fi
fi
sudo docker image prune -f >/dev/null
"${C[@]}" ps
API_HOST="$(getval API_HOST)"
ready=""
for _ in $(seq 1 12); do              # the API may still be starting
  curl -fsS --max-time 10 "https://$API_HOST/v1/ready" && { ready=1; echo "  <- API ready"; break; }
  sleep 5
done
[ -n "$ready" ] || die "The API at https://$API_HOST is not ready. See: ${C[*]} logs --tail 80 api"
check_sites
