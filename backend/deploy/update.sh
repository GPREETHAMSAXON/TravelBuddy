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
chmod -R a+rX ..                  # in case files came from Windows

ensure_env
s3_changed="$(write_s3_json)"
if [[ " $* " != *" --no-admin "* ]]; then
  build_frontends
fi
mkdir -p panel-dist

./backup.sh                       # a fresh backup before every update
"${C[@]}" build
"${C[@]}" up -d                   # runs new migrations, then the new API
if [ -n "$s3_changed" ]; then
  "${C[@]}" restart seaweedfs     # it reads s3.json at start
fi
ensure_buckets
sudo docker image prune -f >/dev/null
"${C[@]}" ps
API_HOST="$(getval API_HOST)"
curl -fsS "https://$API_HOST/v1/ready" && echo "  <- API ready"
echo "Admin panel: https://$(getval PANEL_HOST)"
