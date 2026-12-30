#!/usr/bin/env bash
# How buddies' identity documents are checked:
#   ./set-kyc.sh manual   every ID goes to Approve / Reject in the panel (launch)
#   ./set-kyc.sh stub     test mode: fake checks pass most IDs by themselves
#                         (refused in production; never for real buddies)
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
mode="${1:-}"
case "$mode" in
  manual|stub) ;;
  *) die "Usage: ./set-kyc.sh manual | stub" ;;
esac
setval KYC_PROVIDER "$mode"
say "Restarting the API with KYC_PROVIDER=$mode"
sudo docker compose -f docker-compose.prod.yml up -d api >/dev/null
for _ in $(seq 1 30); do
  curl -fsS "https://$(getval API_HOST)/v1/ready" >/dev/null 2>&1 && break
  sleep 2
done
curl -fsS "https://$(getval API_HOST)/v1/ready" >/dev/null || die "The API didn't come back: sudo docker compose -f docker-compose.prod.yml logs --tail 40 api"
if [ "$mode" = manual ]; then
  ok "Every new ID now waits for you in the panel: Buddies → the buddy → Approve or Reject."
  echo "   Aadhaar (DigiLocker) is hidden in the app until a KYC vendor is connected."
  echo "   Cases already approved under test mode keep their badge; check them in the panel."
else
  warn "Test mode: IDs pass by themselves. Switch back with ./set-kyc.sh manual before real buddies sign up."
fi
