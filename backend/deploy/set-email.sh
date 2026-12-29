#!/usr/bin/env bash
# Turns on email (sign-up codes, password resets, receipts) through Gmail or
# any SMTP service, sends a test email, then restarts the API.
#
# Gmail: turn on 2-Step Verification for the account, then create an app
# password at https://myaccount.google.com/apppasswords (16 letters).
# Gmail sends about 500 emails a day, enough for testing and a small launch.
#
# Run on the server:  cd ~/travelbuddy/backend/deploy && ./set-email.sh
# You type the password here; it is not shown, logged or sent anywhere else.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh
[ -f .env ] || die "No .env here. Run setup.sh first."

say "Email account"
echo "Type the Gmail address the codes are sent from (the one you made the app password for)."
while :; do
  read -r -p "Send from: " from
  from="${from// /}"
  [[ "$from" =~ ^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$ ]] && break
  echo "  Type a full address, like yourname@gmail.com"
done
host=smtp.gmail.com
if [[ "$from" != *@gmail.com && "$from" != *@googlemail.com ]]; then
  read -r -p "SMTP server [smtp.gmail.com]: " h
  host="${h:-smtp.gmail.com}"
fi
read -r -p "SMTP user name [$from]: " user
user="${user:-$from}"
echo "App password: the 16 letters Google showed you (typing stays hidden; paste with right-click)."
read -r -s -p "App password: " pass; echo
pass="${pass// /}" # Google shows it in groups of four
[ -n "$pass" ] || die "The password is empty."

say "Sending a test email to $from"
# Port 587 with STARTTLS (AWS blocks port 25).
# The settings go to the container in a private file: this sudo drops the
# environment (-E is not supported), and arguments would show in ps.
envf="$(mktemp)"; chmod 600 "$envf"
trap 'rm -f "$envf"' EXIT
printf 'TB_FROM=%s\nTB_USER=%s\nTB_PASS=%s\nTB_HOST=%s\n' "$from" "$user" "$pass" "$host" > "$envf"
if ! sudo docker run --rm --env-file "$envf" python:3.13-alpine python -c '
import os, smtplib, ssl
from email.message import EmailMessage
m = EmailMessage()
m["From"] = "TravelBuddy <%s>" % os.environ["TB_FROM"]
m["To"] = os.environ["TB_FROM"]
m["Subject"] = "TravelBuddy email works"
m.set_content("Sign-up codes and password resets will now be sent from this address.")
with smtplib.SMTP(os.environ["TB_HOST"], 587, timeout=20) as s:
    s.starttls(context=ssl.create_default_context())
    s.login(os.environ["TB_USER"], os.environ["TB_PASS"])
    s.send_message(m)
'; then
  die "Could not send. Check the address and app password (not your normal password), then run this again."
fi
echo "  Sent. Check the inbox of $from."

setval EMAIL_PROVIDER smtp
setval SMTP_HOST "$host"
setval SMTP_PORT 587
setval SMTP_USERNAME "$user"
setval SMTP_PASSWORD "$pass"
setval EMAIL_FROM "TravelBuddy <$from>"
chmod 600 .env
unset pass

say "Restarting the API"
sudo docker compose -f docker-compose.prod.yml up -d api
sleep 5
if curl -fsS "https://$(getval API_HOST)/v1/health" >/dev/null; then
  say "Done. Email codes now go to people's inboxes (from $from)."
else
  die "The API did not come back. See: sudo docker compose -f docker-compose.prod.yml logs --tail 50 api"
fi
