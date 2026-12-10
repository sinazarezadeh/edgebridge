#!/bin/sh
set -eu

runtime=${EDGEBRIDGE_RUNTIME_DIR:-/opt/edgebridge/runtime}
container=${EDGEBRIDGE_CADDY_CONTAINER:-divannameh-proxy-1}
route_file="$runtime/Caddyfile"
state_file="$runtime/.caddy-sync.sha256"

[ -f "$route_file" ] || exit 0
command -v docker >/dev/null 2>&1 || exit 0
docker inspect "$container" >/dev/null 2>&1 || exit 0

hash=$(sha256sum "$route_file" | awk '{print $1}')
old=$(cat "$state_file" 2>/dev/null || true)
[ "$hash" = "$old" ] && exit 0

# The existing Caddyfile remains immutable. The merged file is placed in the
# container's writable /tmp and loaded through Caddy's normal reload command.
docker cp "$route_file" "$container:/tmp/edgebridge-routes.Caddyfile"
docker exec "$container" sh -ec \
  'cat /etc/caddy/Caddyfile /tmp/edgebridge-routes.Caddyfile > /tmp/edgebridge-merged.Caddyfile
   caddy reload --config /tmp/edgebridge-merged.Caddyfile --adapter caddyfile'
printf '%s\n' "$hash" > "$state_file"
