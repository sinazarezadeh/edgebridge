#!/bin/sh
set -eu

[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
command -v docker >/dev/null 2>&1 || { echo 'Docker is required.' >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo 'curl is required for the health check.' >&2; exit 1; }

ROOT=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
COMPOSE="${ROOT}/deploy/compose/docker-compose.vps.yml"
ENV_FILE="${EDGE_VPS_ENV_FILE:-${ROOT}/.env.vps}"
[ -f "$COMPOSE" ] || { echo "Missing compose file: $COMPOSE" >&2; exit 1; }
[ -f "$ENV_FILE" ] || { echo "Missing secret environment: $ENV_FILE" >&2; exit 1; }

NGINX_WAS_ACTIVE=0
if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet nginx.service; then
  NGINX_WAS_ACTIVE=1
fi

echo 'Building the Controller image...'
docker compose --env-file "$ENV_FILE" -f "$COMPOSE" build controller
echo 'Replacing only the Controller container...'
docker compose --env-file "$ENV_FILE" -f "$COMPOSE" up -d --no-deps controller

healthy=0
i=1
while [ "$i" -le 30 ]; do
  if curl -fsS --max-time 5 http://127.0.0.1:18081/health >/dev/null; then
    healthy=1
    break
  fi
  sleep 1
  i=$((i + 1))
done
[ "$healthy" = 1 ] || { echo 'Controller health check failed after 30 seconds.' >&2; exit 1; }
if [ "$NGINX_WAS_ACTIVE" = 1 ] && ! systemctl is-active --quiet nginx.service; then
  echo 'Nginx was active before the update but is not active now.' >&2
  exit 1
fi
echo 'EdgeBridge Controller updated; PostgreSQL and Nginx were not restarted.'
