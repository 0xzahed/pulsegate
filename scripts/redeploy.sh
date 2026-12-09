#!/usr/bin/env bash
# Rebuild and restart PulseGate services.
#
# Some Docker installs (for example Docker from snap with AppArmor) refuse to
# signal running containers ("cannot stop container: permission denied"). This
# script works around that: it turns off the restart policy, asks the process to
# exit from inside the container, then lets compose recreate it.
#
# Usage: scripts/redeploy.sh [service ...]     (default: api pulse gateway dashboard)
set -euo pipefail
cd "$(dirname "$0")/.."
services=("$@")
[ ${#services[@]} -eq 0 ] && services=(api pulse gateway dashboard)

docker compose build "${services[@]}"
for s in "${services[@]}"; do
  for c in $(docker compose ps -q "$s" 2>/dev/null); do
    if ! docker stop -t 5 "$c" >/dev/null 2>&1; then
      docker update --restart=no "$c" >/dev/null
      docker exec "$c" kill -TERM 1 >/dev/null 2>&1 || true
      for _ in $(seq 1 20); do
        [ "$(docker inspect -f '{{.State.Status}}' "$c")" != "running" ] && break
        sleep 0.5
      done
    fi
  done
done
docker compose up -d --no-deps "${services[@]}"
docker ps -a --filter status=created --format "{{.ID}} {{.Names}}" | grep "_pulsegate-" | cut -d" " -f1 | xargs -r docker rm >/dev/null
