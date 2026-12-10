#!/bin/sh
set -eu

runtime=${EDGEBRIDGE_RUNTIME_DIR:-/opt/edgebridge/runtime}
container=${EDGEBRIDGE_CADDY_CONTAINER:-divannameh-proxy-1}
route_file="$runtime/Caddyfile"

[ -f "$route_file" ] || exit 0
command -v docker >/dev/null 2>&1 || exit 0
docker inspect "$container" >/dev/null 2>&1 || exit 0

gateway=$(docker inspect "$container" --format '{{range .NetworkSettings.Networks}}{{.Gateway}}{{end}}' 2>/dev/null || true)
gateway=${gateway:-172.17.0.1}
controller_host=${EDGEBRIDGE_CONTROLLER_HOST:-}

# The existing Caddyfile remains immutable. The merged file is placed in the
# container's writable /tmp and loaded through Caddy's normal reload command.
docker cp "$route_file" "$container:/tmp/edgebridge-routes.Caddyfile"
if [ -n "$controller_host" ]; then
  printf '%s\n' "$controller_host {" "    reverse_proxy http://$gateway:18081" "}" > "$runtime/.controller.Caddyfile"
  docker cp "$runtime/.controller.Caddyfile" "$container:/tmp/edgebridge-controller.Caddyfile"
else
  docker exec "$container" sh -ec ': > /tmp/edgebridge-controller.Caddyfile'
fi
for cert_dir in "$runtime"/certs/*; do
  [ -d "$cert_dir" ] || continue
  if [ -f "$cert_dir/fullchain.pem" ] || [ -f "$cert_dir/privkey.pem" ]; then
    cert_paths="$cert_dir"
    nested=0
  else
    cert_paths="$cert_dir"/*
    nested=1
  fi
  for cert_path in $cert_paths; do
    [ -d "$cert_path" ] || continue
    if [ "$nested" = 1 ]; then rel="$(basename "$cert_dir")/$(basename "$cert_path")"; else rel="$(basename "$cert_dir")"; fi
    docker exec "$container" mkdir -p "/tmp/edgebridge-certs/$rel"
    [ -f "$cert_path/fullchain.pem" ] && docker cp "$cert_path/fullchain.pem" "$container:/tmp/edgebridge-certs/$rel/fullchain.pem"
    [ -f "$cert_path/privkey.pem" ] && docker cp "$cert_path/privkey.pem" "$container:/tmp/edgebridge-certs/$rel/privkey.pem"
  done
done
docker exec "$container" sh -ec \
  'cat /etc/caddy/Caddyfile /tmp/edgebridge-controller.Caddyfile /tmp/edgebridge-routes.Caddyfile > /tmp/edgebridge-merged.Caddyfile
   caddy reload --config /tmp/edgebridge-merged.Caddyfile --adapter caddyfile'
