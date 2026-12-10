#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
PUBLIC_IP="${1:?Usage: install.sh PUBLIC_IP RATHOLE_TOKEN}"
TOKEN="${2:?Usage: install.sh PUBLIC_IP RATHOLE_TOKEN}"
command -v docker >/dev/null 2>&1 || { echo 'Docker is required; install Docker first.' >&2; exit 1; }
install -d -m 0750 /opt/edgebridge
cat > /opt/edgebridge/rathole-server.toml <<EOF
[server]
bind_addr = "0.0.0.0:2333"
[server.transport]
type = "tcp"
[server.transport.tcp]
keepalive_secs = 30
# EdgeBridge appends service routes and reloads this file.
EOF
printf '%s\n' "$TOKEN" > /opt/edgebridge/rathole.token
chmod 0600 /opt/edgebridge/rathole-server.toml /opt/edgebridge/rathole.token
docker pull rapiz1/rathole:v0.5.0
docker rm -f edgebridge-rathole-server >/dev/null 2>&1 || true
docker run -d --name edgebridge-rathole-server --restart unless-stopped --network host --user 0:0 -v /opt/edgebridge/rathole-server.toml:/etc/rathole.toml:ro rapiz1/rathole:v0.5.0 --server /etc/rathole.toml
echo "Rathole server installed on ${PUBLIC_IP}:2333. Keep Nginx/Caddy on 80/443 unchanged."
