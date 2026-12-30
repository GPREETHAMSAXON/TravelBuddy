#!/usr/bin/env bash
# Moves this server from test mode (APP_ENV=staging) to production.
#
#   ./go-live.sh            check only: lists what still stands in the way
#   ./go-live.sh --switch   asks for the live Razorpay keys, switches, and
#                           rolls back by itself if the API won't start
#   ./go-live.sh --back     return to test mode (restores the saved settings)
#
# Production differs from test mode in what it refuses: sample hotel and
# rental offers, test payment keys, codes written to logs, SOS alerts that
# can't text anyone, and documents passed without a person looking.
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
mode="${1:-}"
C=(sudo docker compose -f docker-compose.prod.yml)
saved=.env.before-production

# What production changes besides the keys.
prod_values=(
  "APP_ENV=production"
  "SMS_PROVIDER=firebase"          # phones verified in the app; no codes in logs
  "PARTNER_HOTEL_PROVIDERS="       # sample partner offers off (your own hotels stay)
  "PARTNER_RENTAL_PROVIDERS="
  "PAYMENTS_ENABLED=true"
  "ADMIN_MFA_REQUIRED=true"
)

check() { # extra -e settings...
  local args=()
  for v in "$@"; do args+=(-e "$v"); done
  "${C[@]}" run --rm --no-deps "${args[@]}" --entrypoint /usr/local/bin/admin api check-config 2>/dev/null
}

hint() {
  case "$1" in
    *rzp_live_*) echo "    → live Razorpay keys: ./go-live.sh --switch asks for them (needs an activated Razorpay account)" ;;
    *SOS_SMS_PROVIDER*) echo "    → SOS texts: ./set-sms.sh once MSG91 and DLT are approved (MSG91 setup tab)" ;;
    *EMAIL_PROVIDER*) echo "    → email codes: ./set-email.sh" ;;
    *PUSH_PROVIDER*) echo "    → push: ./set-firebase.sh" ;;
    *KYC_PROVIDER*) echo "    → ID checks: ./set-kyc.sh manual" ;;
    *FIREBASE_PROJECT_ID*) echo "    → phone sign-in: ./set-firebase.sh" ;;
  esac
}

report() { # output of check
  local blockers=0
  while IFS= read -r line; do
    case "$line" in
      "✗ "*) blockers=$((blockers + 1)); echo "  $line"; hint "$line" ;;
    esac
  done <<<"$1"
  return $blockers
}

case "$mode" in
  "")
    say "Production preflight (nothing is changed)"
    out="$(check "${prod_values[@]}" || true)"
    grep -q "settings OK\|^✗" <<<"$out" || die "Couldn't run the check (is the API image built? run ./update.sh)."
    if grep -q "settings OK" <<<"$out"; then
      ok "Ready. Run ./go-live.sh --switch"
    elif report "$out"; then
      ok "Ready. Run ./go-live.sh --switch"
    else
      n=$(grep -c '^✗' <<<"$out" || true)
      warn "$n thing(s) to sort out first (above)."
      if [ "$n" -eq 1 ] && grep -q rzp_live_ <<<"$out"; then
        echo "  Only the live Razorpay keys are left: ./go-live.sh --switch"
      fi
    fi
    ;;

  --switch)
    [ "$(getval APP_ENV)" != production ] || die "Already in production."
    say "Checking everything except the payment keys"
    out="$(check "${prod_values[@]}" || true)"
    grep -q "settings OK\|^✗" <<<"$out" || die "Couldn't run the check (is the API image built? run ./update.sh)."
    others="$(grep '^✗' <<<"$out" | grep -v rzp_live_ || true)"
    if [ -n "$others" ]; then
      report "$others" || true
      die "Sort those out first; nothing was changed."
    fi

    say "Live Razorpay keys (Razorpay → Accounts & Settings → API Keys, in Live mode)"
    read -r -p "Live key ID (rzp_live_…): " key_id
    [[ "$key_id" == rzp_live_* ]] || die "A live key ID starts with rzp_live_."
    read -r -s -p "Live key secret (hidden): " key_secret; echo
    [ -n "$key_secret" ] || die "The key secret is empty."
    echo "Live webhook: Razorpay (Live mode) → Webhooks → Add: https://$(getval API_HOST)/v1/webhooks/razorpay"
    echo "  events: payment.captured, payment.failed, refund.processed, refund.failed, order.paid, payment.authorized"
    read -r -s -p "Live webhook secret (hidden): " hook; echo
    [ ${#hook} -ge 12 ] || die "Use a webhook secret of at least 12 characters (the same one you typed in Razorpay)."

    say "Switching (your current settings are saved in $saved)"
    cp -p .env "$saved"; chmod 600 "$saved"
    for kv in "${prod_values[@]}"; do setval "${kv%%=*}" "${kv#*=}"; done
    setval RAZORPAY_KEY_ID "$key_id"
    setval RAZORPAY_KEY_SECRET "$key_secret"
    setval RAZORPAY_WEBHOOK_SECRET "$hook"
    chmod 600 .env
    out="$(check || true)"
    if ! grep -q "settings OK" <<<"$out"; then
      cp -p "$saved" .env
      report "$out" || true
      die "Production settings didn't pass, so test mode was put back. Nothing else changed."
    fi
    "${C[@]}" up -d api ai >/dev/null
    for _ in $(seq 1 45); do
      curl -fsS "https://$(getval API_HOST)/v1/ready" >/dev/null 2>&1 && break
      sleep 2
    done
    if ! curl -fsS "https://$(getval API_HOST)/v1/ready" >/dev/null 2>&1; then
      cp -p "$saved" .env
      "${C[@]}" up -d api ai >/dev/null
      die "The API didn't start in production, so test mode was put back. See: ${C[*]} logs --tail 60 api"
    fi
    ok "TravelBuddy is in production: real payments, no sample offers, every ID checked by a person."
    echo "  Next: one small real payment and a refund from the app, then check them in Razorpay."
    echo "  To go back to test mode: ./go-live.sh --back"
    ;;

  --back)
    [ -f "$saved" ] || die "No saved test-mode settings ($saved)."
    cp -p "$saved" .env
    "${C[@]}" up -d api ai >/dev/null
    ok "Back in test mode (APP_ENV=$(getval APP_ENV)). The live keys were removed from .env."
    ;;

  *) die "Usage: ./go-live.sh [--switch | --back]" ;;
esac
