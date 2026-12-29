#!/usr/bin/env bash
# Rebuild and restart after you copy new backend code to the server.
# Data (database, photos, certificates) is kept.
set -euo pipefail
cd "$(dirname "$0")"
C=(sudo docker compose -f docker-compose.prod.yml)
chmod -R a+rX ..                  # code copied from Windows
API_HOST="$(grep -E '^API_HOST=' .env | cut -d= -f2-)"

if [ "${1:-}" != "--no-admin" ]; then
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
