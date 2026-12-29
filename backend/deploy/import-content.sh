#!/usr/bin/env bash
# One-time copy of the admin panel's content from its Supabase project into
# this server: tags, destinations, hotels, reels, Home sections and items,
# with their photos and videos. Safe to run again (existing rows are kept).
#
#   cd ~/travelbuddy/backend/deploy && ./import-content.sh
#
# Asks for the Supabase project URL and anon (public) key: Supabase >
# Project Settings > API.
set -euo pipefail
cd "$(dirname "$0")"
C=(sudo docker compose -f docker-compose.prod.yml)
# shellcheck source=lib.sh
. ./lib.sh

# His panel's project (from content-admin/supabase/seeds).
DEFAULT_URL=https://dkaqkhswdgwyuwsfxvix.supabase.co
read -rp "Supabase project URL [$DEFAULT_URL]: " SUPABASE_URL
SUPABASE_URL="${SUPABASE_URL:-$DEFAULT_URL}"
echo "The anon (public) key: Supabase > Project Settings > API Keys, or VITE_SUPABASE_ANON_KEY in his .env."
read -rsp "Supabase anon key (hidden): " SUPABASE_ANON_KEY; echo
[ -n "$SUPABASE_ANON_KEY" ] || die "The anon key is needed to read his tables."
BUCKET="$(getval CONTENT_S3_BUCKET)"
BASE="https://$(getval MEDIA_HOST)/$BUCKET"
WORK="$(mktemp -d)"
# The containers write as root, so the clean-up needs sudo.
trap 'sudo rm -rf "$WORK"' EXIT

say "Reading from Supabase"
sudo docker run --rm -v "$PWD":/deploy:ro -v "$WORK":/out \
  -e SUPABASE_URL="$SUPABASE_URL" -e SUPABASE_ANON_KEY="$SUPABASE_ANON_KEY" -e CONTENT_BASE="$BASE" \
  python:3.13-alpine python3 /deploy/import_supabase_content.py /out

say "Uploading photos and videos"
sudo docker run --rm --network travelbuddy-prod_default -v "$WORK/files":/files:ro \
  -e AWS_ACCESS_KEY_ID="$(getval S3_ACCESS_KEY_ID)" \
  -e AWS_SECRET_ACCESS_KEY="$(getval S3_SECRET_ACCESS_KEY)" \
  -e AWS_DEFAULT_REGION=ap-south-1 \
  amazon/aws-cli --endpoint-url http://seaweedfs:8333 s3 cp /files "s3://$BUCKET/" --recursive \
  --cache-control "public, max-age=31536000, immutable" --only-show-errors

say "Loading the rows"
"${C[@]}" exec -T postgres psql -U travelbuddy -d travelbuddy -v ON_ERROR_STOP=1 -q < "$WORK/content.sql"

echo
echo "Done. Check https://$(getval PANEL_HOST) (Reels, Destinations, Hotels, App content)."
