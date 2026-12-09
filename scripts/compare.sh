#!/usr/bin/env bash
# Compare balancing algorithms under a fault on api-2.
# Usage: scripts/compare.sh [slow|error|kill|none] [duration] [vus]
# Needs the stack running (docker compose up -d) and ADMIN_EMAIL/ADMIN_PASSWORD from .env.
set -euo pipefail
cd "$(dirname "$0")/.."
set -a; source .env; set +a
MODE=${1:-slow}; DUR=${2:-30s}; VUS=${3:-100}
API=http://localhost:8081/api/v1
TOKEN=$(curl -sf -X POST $API/auth/login -H 'Content-Type: application/json' \
  -d "{\"email\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASSWORD\"}" | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')
auth=(-H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json')
POOL=$(curl -sf "${auth[@]}" $API/pools | python3 -c 'import sys,json;print([p["id"] for p in json.load(sys.stdin) if p["name"]=="api"][0])')
VICTIM=$(curl -sf "${auth[@]}" $API/pools | python3 -c 'import sys,json;print([b["id"] for p in json.load(sys.stdin) for b in p["backends"] if b["name"]=="api-2"][0])')
curl -sf -o /dev/null http://localhost:8080/_pulsegate/health || { echo "gateway is not reachable on :8080" >&2; exit 1; }
mkdir -p loadtest/results

for algo in round_robin least_conn adaptive; do
  curl -sf -X PATCH "${auth[@]}" $API/pools/$POOL -d "{\"algorithm\":\"$algo\"}" >/dev/null
  if [ "$MODE" != none ]; then
    curl -sf -X POST "${auth[@]}" $API/chaos/$VICTIM -d "{\"mode\":\"$MODE\",\"duration_sec\":600}" >/dev/null
    sleep 12   # let Pulse notice, like a fault that started a while ago
  fi
  docker run --rm --user "$(id -u):$(id -g)" --network pulsegate_default -v "$PWD/loadtest:/scripts" grafana/k6 run -q \
    -e TARGET=http://gateway:8080 -e VUS="$VUS" -e DURATION="$DUR" -e NAME="${MODE}-${algo}" /scripts/baseline.js 2>/dev/null | tail -1
  curl -sf -X DELETE "${auth[@]}" $API/chaos/$VICTIM >/dev/null || true
  sleep 75   # wait out recovery and slow start before the next run
done
curl -sf -X PATCH "${auth[@]}" $API/pools/$POOL -d '{"algorithm":"adaptive"}' >/dev/null
