# Shared steps for setup.sh and update.sh. Source it from backend/deploy:
#   . ./lib.sh
# Needs: getval (reads .env) and COMPOSE (the compose command array).

say() { printf '\n\033[1;36m==> %s\033[0m\n' "$*"; }
die() { printf '\n\033[1;31mERROR: %s\033[0m\n' "$*" >&2; exit 1; }
ok() { printf '\033[1;32m✓ %s\033[0m\n' "$*"; }
warn() { printf '\033[1;33m! %s\033[0m\n' "$*"; }

getval() { grep -E "^$1=" .env | head -1 | cut -d= -f2- | sed 's/[[:space:]]*#.*$//'; }

# setval KEY VALUE: set KEY=VALUE in .env (values may contain / + =).
setval() {
  local key="$1" val="$2" tmp
  tmp="$(mktemp)"
  # The value goes through the environment: awk -v would turn \n into a newline.
  TB_VAL="$val" awk -v k="$key" 'BEGIN{done=0; v=ENVIRON["TB_VAL"]}
    $0 ~ "^"k"=" {print k"="v; done=1; next} {print}
    END{if(!done) print k"="v}' .env > "$tmp"
  cat "$tmp" > .env && rm -f "$tmp"
}

# Settings added after the first setup: fill them in from what's there.
ensure_env() {
  local api; api="$(getval API_HOST)"
  [ -n "$(getval PANEL_HOST)" ] || setval PANEL_HOST "panel.${api#api.}"
  [ -n "$(getval CONTENT_S3_BUCKET)" ] || setval CONTENT_S3_BUCKET travelbuddy-content
  [ -n "$(getval WEB_HOST)" ] || setval WEB_HOST "web.${api#api.}"
}

# s3.json: the API's key, and read-only access for everyone to the content
# bucket (photos and videos the app shows). Prints "changed" if it changed.
write_s3_json() {
  local tmp; tmp="$(mktemp)"
  cat > "$tmp" <<JSON
{
  "identities": [
    {
      "name": "travelbuddy-api",
      "credentials": [
        { "accessKey": "$(getval S3_ACCESS_KEY_ID)", "secretKey": "$(getval S3_SECRET_ACCESS_KEY)" }
      ],
      "actions": ["Admin", "Read", "List", "Tagging", "Write"]
    },
    {
      "name": "anonymous",
      "actions": ["Read:$(getval CONTENT_S3_BUCKET)"]
    }
  ]
}
JSON
  if ! cmp -s "$tmp" s3.json 2>/dev/null; then
    cat "$tmp" > s3.json
    echo changed
  fi
  rm -f "$tmp"
  chmod 644 s3.json
}

# The backend's console (admin-dist/) and the admin panel (panel-dist/),
# built in a Node container and served by Caddy.
# refill DIR SRC: replace DIR's contents with SRC's, keeping DIR itself.
# Caddy mounts DIR; deleting and recreating it would leave Caddy serving
# the old, empty folder (404) until it restarts.
refill() {
  mkdir -p "$1"
  find "$1" -mindepth 1 -delete
  cp -r "$2"/. "$1"/
}

build_frontends() {
  local backend repo
  backend="$(cd .. && pwd)"
  repo="$(cd ../.. && pwd)"
  say "Building the backend console"
  sudo docker run --rm -v "$backend":/w -w /w/admin -e HOME=/tmp \
    --user "$(id -u):$(id -g)" node:22-alpine sh -c "npm ci --no-audit --no-fund && npm run build"
  refill admin-dist ../admin/dist
  printf '{ "apiBaseUrl": "https://%s" }\n' "$(getval API_HOST)" > admin-dist/config.json

  if [ -f "$repo/content-admin/package.json" ]; then
    say "Building the admin panel"
    sudo docker run --rm -v "$repo/content-admin":/w -w /w -e HOME=/tmp \
      --user "$(id -u):$(id -g)" node:22-alpine sh -c "npm ci --no-audit --no-fund && npx vite build"
    refill panel-dist "$repo/content-admin/dist"
  else
    echo "  content-admin/ is not here; skipping the panel"
    mkdir -p panel-dist
  fi
}

# The website (web-dist/): the newest "web-v<n>" release on GitHub, which
# .github/workflows/web.yml builds and tests. Flutter is too big for this
# server, so the site is built there, not here. Nothing changes when the
# newest build is already here; a failed download keeps the current site.
fetch_website() {
  local repo api tag url tmp
  repo="$(getval WEB_RELEASE_REPO || true)"
  if [ -z "$repo" ]; then
    repo="$(git -C .. remote get-url origin 2>/dev/null | sed -E 's#^(https://github.com/|git@github.com:)##; s#\.git$##')"
  fi
  mkdir -p web-dist
  [ -n "$repo" ] || { warn "No GitHub repo for the website; set WEB_RELEASE_REPO in .env"; return 0; }
  say "Checking for a new website build ($repo)"
  api="$(curl -fsS --max-time 20 "https://api.github.com/repos/$repo/releases?per_page=30" 2>/dev/null)" || {
    warn "Could not reach GitHub; keeping the current website"; return 0; }
  read -r tag url < <(printf '%s' "$api" | python3 -c '
import json, sys
for r in json.load(sys.stdin):
    if r["tag_name"].startswith("web-v") and not r["draft"]:
        for a in r["assets"]:
            if a["name"] == "travelbuddy-web.tar.gz":
                print(r["tag_name"], a["browser_download_url"]); sys.exit()
') || true
  if [ -z "${tag:-}" ]; then
    echo "  No website build published yet (the Website workflow makes one)"
    return 0
  fi
  if [ "$(cat .web-version 2>/dev/null || true)" = "$tag" ] && [ -f web-dist/index.html ]; then
    echo "  Website is up to date ($tag)"
    return 0
  fi
  tmp="$(mktemp -d)"
  if curl -fsSL --max-time 180 "$url" -o "$tmp/web.tar.gz" && tar -xzf "$tmp/web.tar.gz" -C "$tmp" && [ -f "$tmp/web/index.html" ]; then
    refill web-dist "$tmp/web"
    echo "$tag" > .web-version
    ok "Website updated to $tag"
  else
    warn "The website download failed; keeping the current one"
  fi
  rm -rf "$tmp"
}

# Creates any missing bucket (media, identity documents, content).
ensure_buckets() {
  say "Checking storage buckets"
  local b i out
  for b in "$(getval S3_BUCKET)" "$(getval KYC_S3_BUCKET)" "$(getval CONTENT_S3_BUCKET)"; do
    for i in $(seq 1 15); do
      out="$(sudo docker run --rm --network travelbuddy-prod_default \
        -e AWS_ACCESS_KEY_ID="$(getval S3_ACCESS_KEY_ID)" \
        -e AWS_SECRET_ACCESS_KEY="$(getval S3_SECRET_ACCESS_KEY)" \
        -e AWS_DEFAULT_REGION=ap-south-1 \
        amazon/aws-cli --endpoint-url http://seaweedfs:8333 s3 mb "s3://$b" 2>&1)" && { echo "  created $b"; break; }
      if echo "$out" | grep -qi "BucketAlreadyExists\|BucketAlreadyOwnedByYou"; then echo "  $b exists"; break; fi
      [ "$i" = 15 ] && die "could not create bucket $b: $out"
      sleep 3 # SeaweedFS is still starting
    done
  done
}

# page_ok URL: the page answers 200 and is the built app (has its root div),
# not an empty folder or an error page.
page_ok() {
  local body
  body="$(curl -fsS --max-time 15 "$1" 2>/dev/null)" || return 1
  [[ "$body" == *'<div id="root"'* || "$body" == *'flutter_bootstrap.js'* ]]
}

# check_sites: loads the admin panel and the backend console after a deploy.
# If either is missing, restarts Caddy once (it may hold an old folder) and
# looks again; still missing stops the deploy with an error.
check_sites() {
  local hosts=("$(getval PANEL_HOST)" "$(getval ADMIN_HOST)" "$(getval WEB_HOST)")
  local names=("Admin panel" "Backend console" "Website")
  local failed=() i
  say "Checking the admin panel, console and website load"
  for i in 0 1 2; do
    [ -n "${hosts[$i]}" ] || continue
    # No build published yet: nothing to check on the website.
    [ "$i" = 2 ] && [ ! -f web-dist/index.html ] && continue
    page_ok "https://${hosts[$i]}/" || failed+=("$i")
  done
  if [ ${#failed[@]} -gt 0 ]; then
    echo "  Not loading yet; restarting Caddy and trying again"
    sudo docker compose -f docker-compose.prod.yml restart caddy >/dev/null
    sleep 5
    local still=()
    for i in "${failed[@]}"; do
      local ok=""
      for _ in 1 2 3 4 5 6; do page_ok "https://${hosts[$i]}/" && { ok=1; break; }; sleep 5; done
      [ -n "$ok" ] || still+=("$i")
    done
    if [ ${#still[@]} -gt 0 ]; then
      for i in "${still[@]}"; do
        printf '\n\033[1;31m  BROKEN: %s https://%s/ does not load.\033[0m\n' "${names[$i]}" "${hosts[$i]}" >&2
      done
      echo "  Look at: ls -la panel-dist admin-dist web-dist; sudo docker compose -f docker-compose.prod.yml logs --tail 50 caddy" >&2
      die "The deploy finished but a website is down (see above)."
    fi
  fi
  for i in 0 1; do
    [ -n "${hosts[$i]}" ] && echo "  OK  ${names[$i]}: https://${hosts[$i]}"
  done
}
