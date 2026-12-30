#!/usr/bin/env bash
# Turns on automatic SOS text messages through MSG91. Run it once your DLT
# registration is approved (see "MSG91 setup" in the review doc):
#
#   ./set-sms.sh
#
# It asks for the MSG91 auth key (hidden) and the two approved template
# IDs, sends one test text to a phone you choose, and only then switches
# SOS texts on. Phone sign-in codes keep going through Firebase.
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh

say "MSG91 account"
echo "Auth key: MSG91 panel → your name (top right) → Authkey. Typing stays hidden; paste with right-click."
read -r -s -p "Auth key: " key; echo
key="${key//[[:space:]]/}"
[ ${#key} -ge 20 ] || die "That doesn't look like an MSG91 auth key."

echo
echo "Template IDs: MSG91 panel → SMS → Templates, the ID of each approved template."
read -r -p "SOS alert template ID (variables ##name## and ##link##): " alert
read -r -p "All-clear template ID (variables ##name## and ##link##): " clear
for t in "$alert" "$clear"; do
  [[ "$t" =~ ^[A-Za-z0-9]{10,40}$ ]] || die "\"$t\" doesn't look like a template ID."
done

echo
read -r -p "Phone for one test text (10 digits, India): " phone
phone="${phone//[^0-9]/}"; phone="${phone#91}"
[ ${#phone} -eq 10 ] || die "Use a 10-digit Indian mobile number."

say "Sending a test SOS text to +91 $phone"
envf="$(mktemp)"; chmod 600 "$envf"
trap 'rm -f "$envf"' EXIT
printf 'TB_KEY=%s\nTB_TPL=%s\nTB_TO=91%s\nTB_LINK=%s\n' "$key" "$alert" "$phone" "https://$(getval API_HOST)/legal/privacy" > "$envf"
out="$(sudo docker run --rm --env-file "$envf" python:3.13-alpine python -c '
import json, os, urllib.request
body = json.dumps({"template_id": os.environ["TB_TPL"], "short_url": "0",
    "recipients": [{"mobiles": os.environ["TB_TO"], "name": "TEST (ignore)", "link": os.environ["TB_LINK"]}]}).encode()
req = urllib.request.Request("https://control.msg91.com/api/v5/flow", data=body, method="POST",
    headers={"authkey": os.environ["TB_KEY"], "Content-Type": "application/json", "Accept": "application/json"})
try:
    print(urllib.request.urlopen(req, timeout=15).read().decode())
except urllib.error.HTTPError as e:
    print(e.read().decode())
' 2>&1)" || true
echo "  MSG91 said: $out"
grep -q '"type" *: *"success"' <<<"$out" || die "MSG91 didn't accept the test. Check the auth key, the template ID and that the template is approved and mapped to your DLT header."
read -r -p "Did the test text arrive on +91 $phone? [y/N] " got
[[ "$got" =~ ^[Yy] ]] || die "Not switched on. MSG91 → Reports shows why a text wasn't delivered (often a template or DLT mismatch)."

say "Switching SOS texts on"
setval SOS_SMS_PROVIDER msg91
setval MSG91_AUTH_KEY "$key"
setval MSG91_SOS_TEMPLATE_ID "$alert"
setval MSG91_SOS_ALL_CLEAR_TEMPLATE_ID "$clear"
chmod 600 .env
sudo docker compose -f docker-compose.prod.yml up -d api >/dev/null
for _ in $(seq 1 30); do
  curl -fsS "https://$(getval API_HOST)/v1/ready" >/dev/null 2>&1 && break
  sleep 2
done
curl -fsS "https://$(getval API_HOST)/v1/ready" >/dev/null || die "The API didn't come back: sudo docker compose -f docker-compose.prod.yml logs --tail 40 api"
ok "SOS alerts now text trusted contacts automatically (and an all-clear when it's resolved)."
