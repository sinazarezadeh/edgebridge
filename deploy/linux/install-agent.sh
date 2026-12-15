#!/bin/sh
set -eu

[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
SOURCE="${1:?Usage: install-agent.sh AGENT_BINARY_OR_URL CONTROLLER_URL AGENT_ID NODE_ID API_TOKEN RATHOLE_REMOTE_ADDR RATHOLE_TOKEN NOISE_PUBLIC_KEY}"
CONTROLLER_URL="${2:?missing Controller URL}"
AGENT_ID="${3:?missing Agent ID}"
NODE_ID="${4:?missing node ID}"
API_TOKEN="${5:?missing API token}"
REMOTE_ADDR="${6:?missing Rathole address}"
RATHOLE_TOKEN="${7:?missing Rathole token}"
NOISE_PUBLIC_KEY="${8:?missing Rathole Noise public key}"
RATHOLE_SOURCE="${9:?missing Rathole binary or URL}"

install -d -m 0700 /etc/edgebridge /var/lib/edgebridge
case "$SOURCE" in
  http://*|https://*) curl -fsSL "$SOURCE" -o /usr/local/bin/edgebridge-agent ;;
  *) install -m 0755 "$SOURCE" /usr/local/bin/edgebridge-agent ;;
esac
case "$RATHOLE_SOURCE" in
  http://*|https://*) curl -fsSL "$RATHOLE_SOURCE" -o /usr/local/bin/rathole ;;
  *) install -m 0755 "$RATHOLE_SOURCE" /usr/local/bin/rathole ;;
esac
chmod 0755 /usr/local/bin/edgebridge-agent /usr/local/bin/rathole
cat > /etc/edgebridge/agent.env <<EOF
EDGE_CONTROLLER_URL=$CONTROLLER_URL
EDGE_AGENT_ID=$AGENT_ID
EDGE_NODE_ID=$NODE_ID
EDGE_API_TOKEN=$API_TOKEN
EDGE_CLIENT_PLATFORM=linux
RATHOLE_BINARY=/usr/local/bin/rathole
RATHOLE_REMOTE_ADDR=$REMOTE_ADDR
RATHOLE_TOKEN=$RATHOLE_TOKEN
RATHOLE_TRANSPORT=noise
RATHOLE_NOISE_REMOTE_PUBLIC_KEY=$NOISE_PUBLIC_KEY
EDGE_RUNTIME_DIR=/var/lib/edgebridge
EOF
chmod 0600 /etc/edgebridge/agent.env
install -m 0644 "$(dirname "$0")/../systemd/edgebridge-agent.service" /etc/systemd/system/edgebridge-agent.service
systemctl daemon-reload
systemctl enable --now edgebridge-agent.service
echo 'EdgeBridge Linux Agent installed and started.'
