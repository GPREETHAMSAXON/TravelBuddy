#!/usr/bin/env bash
# Show the latest sign-in codes from the API log (while EMAIL_PROVIDER and
# SMS_PROVIDER are "log"). ./otp.sh -f keeps watching for new ones.
cd "$(dirname "$0")"
if [ "${1:-}" = "-f" ]; then
  sudo docker compose -f docker-compose.prod.yml logs -f --since 1m api | grep --line-buffered -E 'DEV (EMAIL|SMS)'
else
  sudo docker compose -f docker-compose.prod.yml logs --since 30m api | grep -E 'DEV (EMAIL|SMS)' | tail -n 10
fi
