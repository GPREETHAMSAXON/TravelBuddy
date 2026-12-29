#!/usr/bin/env bash
# Puts your Razorpay keys into .env and restarts the API.
# Run on the server:  cd ~/travelbuddy/backend/deploy && ./set-razorpay.sh
# You type the keys here; nothing is echoed, logged or sent anywhere else.
set -euo pipefail
cd "$(dirname "$0")"
. ./lib.sh
[ -f .env ] || die "No .env here. Run setup.sh first."

say "Razorpay keys (Dashboard > Account & Settings > API Keys)"
read -r -p "Key ID (starts with rzp_test_ or rzp_live_): " key_id
case "$key_id" in
  rzp_test_*|rzp_live_*) ;;
  *) die "That doesn't look like a Razorpay key ID." ;;
esac
if [ "$(getval APP_ENV)" != "production" ] && [ "${key_id#rzp_live_}" != "$key_id" ]; then
  die "This server is a test server (APP_ENV=$(getval APP_ENV)). Use a rzp_test_ key."
fi
read -r -s -p "Key secret (hidden): " key_secret; echo
[ -n "$key_secret" ] || die "The key secret is empty."

say "Webhook secret"
echo "In Razorpay: Accounts & Settings > Webhooks > Add new webhook"
echo "  URL:    https://$(getval API_HOST)/v1/webhooks/razorpay"
echo "  Events: payment.authorized, payment.captured, payment.failed, order.paid, refund.processed, refund.failed"
echo "  Secret: any long random text you choose; type the same text below."
read -r -s -p "Webhook secret (hidden, Enter to make one): " hook; echo
if [ -z "$hook" ]; then
  hook="$(openssl rand -hex 24)"
  echo "Made one. Paste this into the Razorpay webhook's Secret field:"
  echo "  $hook"
fi

setval PAYMENT_PROVIDER razorpay
setval RAZORPAY_KEY_ID "$key_id"
setval RAZORPAY_KEY_SECRET "$key_secret"
setval RAZORPAY_WEBHOOK_SECRET "$hook"
chmod 600 .env
unset key_secret hook

say "Restarting the API"
sudo docker compose -f docker-compose.prod.yml up -d api
sleep 5
if curl -fsS "https://$(getval API_HOST)/v1/health" >/dev/null; then
  say "Done. The API is up with your Razorpay keys."
else
  die "The API did not come back. See: sudo docker compose -f docker-compose.prod.yml logs --tail 50 api"
fi
