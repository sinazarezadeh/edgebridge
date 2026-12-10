#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || exit 1

if [ -n "${EDGE_VPS_ENV_FILE:-}" ] && [ -f "$EDGE_VPS_ENV_FILE" ]; then
  ENV_FILE="$EDGE_VPS_ENV_FILE"
else
  ENV_FILE=""
fi
for compose in /home/edgebridge/edgebridge/deploy/compose/docker-compose.vps.yml /opt/edgebridge/edgebridge/deploy/compose/docker-compose.vps.yml /root/edgebridge/deploy/compose/docker-compose.vps.yml; do
  if [ -f "$compose" ]; then
    if [ -n "$ENV_FILE" ]; then docker compose --env-file "$ENV_FILE" -f "$compose" down || true; else docker compose -f "$compose" down || true; fi
    break
  fi
done
docker rm -f edgebridge-rathole-server >/dev/null 2>&1 || true
systemctl disable --now edgebridge-caddy-sync.path >/dev/null 2>&1 || true
rm -f /usr/local/sbin/edgebridge-caddy-sync /etc/systemd/system/edgebridge-caddy-sync.service /etc/systemd/system/edgebridge-caddy-sync.path
systemctl daemon-reload
echo 'EdgeBridge VPS services removed; existing Nginx/Caddy containers were not touched.'
