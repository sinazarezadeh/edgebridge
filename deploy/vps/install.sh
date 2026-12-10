#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
PUBLIC_IP="${1:?Usage: install.sh PUBLIC_IP RATHOLE_TOKEN}"
TOKEN="${2:?Usage: install.sh PUBLIC_IP RATHOLE_TOKEN}"
command -v docker >/dev/null 2>&1 || { echo 'Docker is required; install Docker first.' >&2; exit 1; }
install -d -m 0750 /opt/edgebridge/runtime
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
docker rm -f edgebridge-rathole-server >/dev/null 2>&1 || true
echo "Rathole runtime prepared for the EdgeBridge Controller on ${PUBLIC_IP}:2333."

install -m 0755 "$(dirname "$0")/edgebridge-caddy-sync.sh" /usr/local/sbin/edgebridge-caddy-sync
install -m 0644 "$(dirname "$0")/../systemd/edgebridge-caddy-sync.service" /etc/systemd/system/edgebridge-caddy-sync.service
install -m 0644 "$(dirname "$0")/../systemd/edgebridge-caddy-sync.path" /etc/systemd/system/edgebridge-caddy-sync.path
systemctl daemon-reload
systemctl enable --now edgebridge-caddy-sync.path
echo "Caddy route synchronizer installed; existing Nginx/Caddy containers are not stopped."
