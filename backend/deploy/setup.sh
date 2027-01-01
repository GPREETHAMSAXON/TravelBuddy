#!/usr/bin/env bash
# One-time (and safe to re-run) setup of TravelBuddy on a fresh Ubuntu server.
#
#   cd ~/travelbuddy/backend/deploy
#   chmod +x *.sh && ./setup.sh
#
# What it does: installs Docker, adds swap, writes .env with fresh secrets and
# free sslip.io host names, builds the admin console, starts every service
# behind Caddy (automatic HTTPS), creates the storage buckets, loads the
# Visakhapatnam catalog, and schedules a nightly database backup.
set -euo pipefail

cd "$(dirname "$0")"
DEPLOY_DIR="$(pwd)"
BACKEND_DIR="$(cd .. && pwd)"
COMPOSE=(sudo docker compose -f docker-compose.prod.yml)


# shellcheck source=lib.sh
. ./lib.sh
b64() { openssl rand -base64 32 | tr -d '\n'; }
hex() { openssl rand -hex "$1"; }

[ -f ../api/Dockerfile ] || die "run this from backend/deploy inside the TravelBuddy backend folder"
# Archives made on Windows can leave files readable by their owner only; the
# containers run as non-root users and must be able to read the code.
chmod -R a+rX "$BACKEND_DIR"

# 1. Docker ------------------------------------------------------------------
if ! command -v docker >/dev/null 2>&1; then
  say "Installing Docker"
  curl -fsSL https://get.docker.com | sudo sh
  sudo usermod -aG docker "$USER" || true
fi
sudo systemctl enable --now docker >/dev/null

# 2. Swap (builds need more memory than running does) -------------------------
if [ "$(swapon --show --noheadings | wc -l)" -eq 0 ]; then
  say "Adding 4 GB of swap"
  sudo fallocate -l 4G /swapfile
  sudo chmod 600 /swapfile
  sudo mkswap /swapfile >/dev/null
  sudo swapon /swapfile
  grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab >/dev/null
fi

# 3. .env ------------------------------------------------------------------------
if [ ! -f .env ]; then
  say "Writing .env with fresh secrets"
  cp env.production.example .env
  chmod 600 .env

  PUBLIC_IP="${PUBLIC_IP:-$(curl -fsS https://checkip.amazonaws.com | tr -d '[:space:]')}"
  [ -n "$PUBLIC_IP" ] || die "could not find this server's public IP; run: PUBLIC_IP=1.2.3.4 ./setup.sh"
  BASE="${PUBLIC_IP//./-}.sslip.io"
  setval API_HOST "api.$BASE"
  setval MEDIA_HOST "media.$BASE"
  setval ADMIN_HOST "admin.$BASE"
  setval PANEL_HOST "panel.$BASE"
  setval WEB_HOST "web.$BASE"

  setval DB_PASSWORD "$(hex 24)"
  setval JWT_SIGNING_KEY "$(b64)"
  setval OTP_SECRET "$(b64)"
  setval KYC_ID_HASH_SECRET "$(b64)"
  setval AI_INTERNAL_TOKEN "$(hex 32)"
  setval PARTNER_LINK_SECRET "$(hex 32)"
  setval S3_ACCESS_KEY_ID "tb$(hex 8)"
  setval S3_SECRET_ACCESS_KEY "$(hex 24)"

  read -rp "Email for HTTPS certificate notices: " ACME_EMAIL
  setval ACME_EMAIL "$ACME_EMAIL"

  echo
  echo "Razorpay TEST keys (dashboard.razorpay.com > Test mode > API keys)."
  read -rp "  RAZORPAY_KEY_ID (rzp_test_...): " RZP_ID
  read -rsp "  RAZORPAY_KEY_SECRET: " RZP_SECRET; echo
  setval RAZORPAY_KEY_ID "$RZP_ID"
  setval RAZORPAY_KEY_SECRET "$RZP_SECRET"
  setval RAZORPAY_WEBHOOK_SECRET "$(hex 16)"
else
  say "Keeping the existing .env"
fi

API_HOST="$(getval API_HOST)"; MEDIA_HOST="$(getval MEDIA_HOST)"; ADMIN_HOST="$(getval ADMIN_HOST)"
case "$(getval RAZORPAY_KEY_ID)" in
  rzp_test_*) ;;
  *) die "RAZORPAY_KEY_ID in .env must be a rzp_test_ key (edit .env, then re-run ./setup.sh)" ;;
esac
[ -n "$(getval RAZORPAY_KEY_SECRET)" ] || die "RAZORPAY_KEY_SECRET is empty in .env"

# 4. Settings added later, SeaweedFS access, web builds ------------------------------
ensure_env
write_s3_json >/dev/null
build_frontends
fetch_website

# 6. Start everything -----------------------------------------------------------------
say "Building and starting the services (first build takes 5-10 minutes)"
"${COMPOSE[@]}" build
"${COMPOSE[@]}" up -d

# 7. Buckets ---------------------------------------------------------------------------
ensure_buckets

# 8. Catalog data ------------------------------------------------------------------------
say "Loading the Visakhapatnam catalog (safe to repeat)"
for i in $(seq 1 30); do
  "${COMPOSE[@]}" exec -T postgres pg_isready -U travelbuddy -d travelbuddy >/dev/null 2>&1 && break
  sleep 2
done
sleep 5   # let migrations finish
for i in 1 2 3; do
  "${COMPOSE[@]}" exec -T postgres psql -U travelbuddy -d travelbuddy -v ON_ERROR_STOP=1 -q \
    < ../api/seeds/visakhapatnam.sql && break
  echo "  catalog load failed, retrying in 10 s"; sleep 10
done

# 9. Nightly backup at 02:30 server time ---------------------------------------------------
chmod +x backup.sh otp.sh update.sh
CRON_LINE="30 2 * * * $DEPLOY_DIR/backup.sh >> $DEPLOY_DIR/backups/backup.log 2>&1"
mkdir -p backups
( crontab -l 2>/dev/null | grep -v "$DEPLOY_DIR/backup.sh" ; echo "$CRON_LINE" ) | crontab -

# 10. Check ---------------------------------------------------------------------------------
say "Waiting for HTTPS (Caddy is getting certificates)"
ok=0
for i in $(seq 1 40); do
  if curl -fsS "https://$API_HOST/v1/ready" >/dev/null 2>&1; then ok=1; break; fi
  sleep 3
done

echo
if [ "$ok" = 1 ]; then
  printf '\033[1;32mTravelBuddy is live.\033[0m\n'
else
  printf '\033[1;33mThe services started, but https://%s/v1/ready did not answer yet.\033[0m\n' "$API_HOST"
  echo "Check ports 80 and 443 are open in the security group, then: ${COMPOSE[*]} logs caddy api"
fi
cat <<INFO

  API            https://$API_HOST
  Admin console  https://$ADMIN_HOST
  Admin panel    https://$(getval PANEL_HOST)
  Website        https://$(getval WEB_HOST)
  Media          https://$MEDIA_HOST

  Build the app with:   --dart-define=API_BASE_URL=https://$API_HOST
  Razorpay webhook URL: https://$API_HOST/v1/webhooks/razorpay
  Webhook secret:       run  grep RAZORPAY_WEBHOOK_SECRET .env

  Sign-in codes:        ./otp.sh
  Make an admin:        ${COMPOSE[*]} run --rm --no-deps --entrypoint /usr/local/bin/admin api grant-admin you@example.com
  Update after changes: ./update.sh
INFO
