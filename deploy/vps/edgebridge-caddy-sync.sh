#!/bin/sh
set -eu

runtime=${EDGEBRIDGE_RUNTIME_DIR:-/opt/edgebridge/runtime}
container=${EDGEBRIDGE_CADDY_CONTAINER:-divannameh-proxy-1}
route_file="$runtime/Caddyfile"

[ -f "$route_file" ] || exit 0
command -v docker >/dev/null 2>&1 || exit 0
docker inspect "$container" >/dev/null 2>&1 || exit 0

# The existing Caddyfile remains immutable. The merged file is placed in the
# container's writable /tmp and loaded through Caddy's normal reload command.
docker cp "$route_file" "$container:/tmp/edgebridge-routes.Caddyfile"
for cert_dir in "$runtime"/certs/*; do
  [ -d "$cert_dir" ] || continue
  name=$(basename "$cert_dir")
  docker exec "$container" mkdir -p "/tmp/edgebridge-certs/$name"
  [ -f "$cert_dir/fullchain.pem" ] && docker cp "$cert_dir/fullchain.pem" "$container:/tmp/edgebridge-certs/$name/fullchain.pem"
  [ -f "$cert_dir/privkey.pem" ] && docker cp "$cert_dir/privkey.pem" "$container:/tmp/edgebridge-certs/$name/privkey.pem"
done
docker exec "$container" sh -ec \
  'cat /etc/caddy/Caddyfile /tmp/edgebridge-routes.Caddyfile > /tmp/edgebridge-merged.Caddyfile
   caddy reload --config /tmp/edgebridge-merged.Caddyfile --adapter caddyfile'
