#!/usr/bin/env bash
# Update the server to the latest code on GitHub and restart.
#
#   cd ~/travelbuddy/backend/deploy && ./update.sh
#
# Pulls main from GitHub (the server's copy is a git clone of the repo, with
# only backend/ checked out), takes a backup, rebuilds and restarts. Data
# (database, photos, certificates) and the server's own .env are kept.
# Options: --no-pull  use the code as it is; --no-admin  skip the console build.
set -euo pipefail
cd "$(dirname "$0")"
C=(sudo docker compose -f docker-compose.prod.yml)

if [[ " $* " != *" --no-pull "* ]] && git -C .. rev-parse --git-dir >/dev/null 2>&1; then
  before="$(git -C .. rev-parse --short HEAD)"
  git -C .. pull --ff-only --quiet
  after="$(git -C .. rev-parse --short HEAD)"
  if [ "$before" = "$after" ]; then
    echo "Already at $after (no new commits)."
  else
    echo "Updated $before -> $after:"
    git -C .. log --oneline "$before..$after" -- backend | head -20
  fi
fi
chmod -R a+rX ..                  # in case files came from Windows
API_HOST="$(grep -E '^API_HOST=' .env | cut -d= -f2-)"

if [[ " $* " != *" --no-admin "* ]]; then
  sudo docker run --rm -v "$(cd .. && pwd)":/w -w /w/admin -e HOME=/tmp \
    --user "$(id -u):$(id -g)" node:22-alpine sh -c "npm ci --no-audit --no-fund && npm run build"
  rm -rf admin-dist && cp -r ../admin/dist admin-dist
  printf '{ "apiBaseUrl": "https://%s" }\n' "$API_HOST" > admin-dist/config.json
fi

./backup.sh                       # a fresh backup before every update
"${C[@]}" build
"${C[@]}" up -d                   # runs new migrations, then the new API
sudo docker image prune -f >/dev/null
"${C[@]}" ps
curl -fsS "https://$API_HOST/v1/ready" && echo "  <- API ready"
