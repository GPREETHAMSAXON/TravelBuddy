#!/usr/bin/env bash
# Passive security scan of the live sites with OWASP ZAP (baseline scan):
# it browses the API, panel and console like a visitor and reports missing
# headers, cookie problems, information leaks and similar. It does not
# attack, log in or change data. Takes about 5 minutes.
#
#   ./security-scan.sh
#
# Reports: reports/zap-<site>-<date>.html (open them on your PC with
#   scp -i ~/Downloads/travelbuddy.pem 'ubuntu@16.4.172.179:~/travelbuddy/backend/deploy/reports/*.html' .)
set -uo pipefail
cd "$(dirname "$0")"
source ./lib.sh
mkdir -p reports
sudo chmod 777 reports
stamp="$(date +%Y%m%d-%H%M)"
summary=""
for site in API_HOST PANEL_HOST ADMIN_HOST WEB_HOST; do
  host="$(getval "$site")"
  [ -n "$host" ] || continue
  name="${site%_HOST}"; name="${name,,}"
  say "Scanning https://$host"
  sudo docker run --rm -v "$PWD/reports:/zap/wrk:rw" -t ghcr.io/zaproxy/zaproxy:stable \
    zap-baseline.py -t "https://$host/" -m 2 -I -j \
    -r "zap-$name-$stamp.html" -J "zap-$name-$stamp.json" 2>&1 | grep -E "^(WARN|FAIL)-|^FAIL|^PASS: [0-9]|^WARN-NEW: [0-9]" | tail -25
  json="reports/zap-$name-$stamp.json"
  if [ -f "$json" ]; then
    counts="$(python3 - "$json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
r = {"High": 0, "Medium": 0, "Low": 0, "Informational": 0}
for s in d.get("site", []):
    for a in s.get("alerts", []):
        k = a.get("riskdesc", "").split(" ")[0]
        r[k] = r.get(k, 0) + 1
print(f'high {r["High"]}, medium {r["Medium"]}, low {r["Low"]}, info {r["Informational"]}')
PY
)"
    summary="$summary\n  $name ($host): $counts"
  fi
done
echo
ok "ZAP baseline finished. Findings by risk:$(printf '%b' "$summary")"
echo "Reports are in $PWD/reports/. Paste the summary above into the chat."
