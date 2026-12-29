#!/usr/bin/env bash
# Load test the live API with k6 (read-only requests; see loadtest/smoke.js).
#   ./loadtest.sh            100 virtual users at peak, about 4 minutes
#   ./loadtest.sh 300        a higher peak
# While it runs, watch the server in another window:  sudo docker stats
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
peak="${1:-100}"
net="$(sudo docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{end}}' "$(sudo docker compose -f docker-compose.prod.yml ps -q api)")"
mkdir -p reports
out="reports/loadtest-$(date +%Y%m%d-%H%M).txt"
say "Load testing with $peak virtual users at peak (about 4 minutes)…"
set +e
sudo docker run --rm --network "$net" -e PEAK="$peak" -v "$PWD/loadtest:/scripts:ro" \
  grafana/k6:latest run --quiet /scripts/smoke.js 2>&1 | tee "$out"
status=${PIPESTATUS[0]}
set -e
echo
if [ "$status" -eq 0 ]; then ok "Passed: under 1% errors and 95% of requests under 0.8 s. Report: $out"
else warn "Some limits were crossed (see the ✗ lines above). Report: $out"; fi
