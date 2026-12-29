#!/usr/bin/env bash
# Turns on phone notifications (FCM) and phone sign-in codes (Firebase
# Authentication) with your Firebase service-account key, then restarts the API.
#
#   1. Firebase console > Project settings > Service accounts >
#      Generate new private key (downloads a .json file).
#   2. Copy it to the server, from Git Bash on your PC:
#        scp -i ~/Downloads/travelbuddy.pem ~/Downloads/<the-file>.json ubuntu@16.4.172.179:~/firebase-key.json
#   3. On the server:
#        cd ~/travelbuddy/backend/deploy && ./set-firebase.sh ~/firebase-key.json
#
# The key goes into .env (readable only by you) and the copied file is deleted.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh
[ -f .env ] || die "No .env here. Run setup.sh first."
key="${1:-$HOME/firebase-key.json}"
[ -f "$key" ] || die "No key file at $key. Copy it with scp first (see the top of this script)."

say "Reading the service-account key"
read -r project oneline < <(python3 - "$key" <<'PY'
import json, sys
k = json.load(open(sys.argv[1]))
if k.get("type") != "service_account" or not k.get("project_id") or not k.get("private_key"):
    sys.exit("This is not a Firebase service-account key (Project settings > Service accounts).")
print(k["project_id"], json.dumps(k, separators=(",", ":")))
PY
) || die "Could not read the key."
echo "Firebase project: $project"

setval PUSH_PROVIDER fcm
setval FCM_CREDENTIALS_JSON "$oneline"
setval FIREBASE_PROJECT_ID "$project"
chmod 600 .env
unset oneline
shred -u "$key" 2>/dev/null || rm -f "$key"

say "Restarting the API"
sudo docker compose -f docker-compose.prod.yml up -d api
sleep 5
if curl -fsS "https://$(getval API_HOST)/v1/health" >/dev/null; then
  say "Done. Phone notifications and Firebase phone codes are on (project $project)."
else
  die "The API did not come back. See: sudo docker compose -f docker-compose.prod.yml logs --tail 50 api"
fi
