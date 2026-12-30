#!/usr/bin/env bash
# Sets the contact shown on the privacy policy and terms (/legal/*):
#   ./set-contacts.sh you@example.com
# The app has the same address built in (lib/api/config.dart); to use a
# different one in the app, set the GRIEVANCE_EMAIL and SUPPORT_EMAIL repo
# variables (GitHub > Settings > Secrets and variables > Actions > Variables).
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
email="${1:-}"
while ! [[ "$email" =~ ^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$ ]]; do
  read -r -p "Grievance email (an inbox you check): " email
done
setval GRIEVANCE_EMAIL "$email"
say "Restarting Caddy so the legal pages show $email"
sudo docker compose -f docker-compose.prod.yml up -d --force-recreate caddy >/dev/null
sleep 3
host="$(getval API_HOST)"
if curl -fsS "https://$host/legal/privacy" | grep -q "$email"; then
  ok "https://$host/legal/privacy now lists $email"
else
  die "The privacy page doesn't show $email yet: sudo docker compose -f docker-compose.prod.yml logs --tail 30 caddy"
fi
