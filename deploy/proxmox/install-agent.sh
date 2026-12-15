#!/bin/sh
set -eu

[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
SOURCE="${1:?Usage: install-agent.sh AGENT_BINARY_OR_URL CONTROLLER_URL AGENT_ID NODE_ID API_TOKEN RATHOLE_REMOTE_ADDR RATHOLE_TOKEN NOISE_PUBLIC_KEY [PROXMOX_ENV] [ENROLL_CONTROLLER_URL] [RATHOLE_BINARY_OR_URL]}"
CONTROLLER_URL="${2:?missing Controller URL}"
AGENT_ID="${3:?missing Agent ID}"
NODE_ID="${4:?missing node ID}"
API_TOKEN="${5:?missing API token}"
REMOTE_ADDR="${6:?missing Rathole address}"
RATHOLE_TOKEN="${7:?missing Rathole token}"
NOISE_PUBLIC_KEY="${8:?missing Rathole Noise public key}"
PROXMOX_ENV="${9:-/etc/edgebridge/proxmox.env}"
ENROLL_CONTROLLER_URL="${10:-${EDGE_CONTROLLER_ENROLL_URL:-$CONTROLLER_URL}}"
RATHOLE_SOURCE="${11:-}"

install -d -m 0700 /etc/edgebridge /var/lib/edgebridge
case "$SOURCE" in
  http://*|https://*) curl -fsSL "$SOURCE" -o /usr/local/bin/edgebridge-agent ;;
  *) install -m 0755 "$SOURCE" /usr/local/bin/edgebridge-agent ;;
esac
if [ -n "$RATHOLE_SOURCE" ]; then
  case "$RATHOLE_SOURCE" in
    http://*|https://*) curl -fsSL "$RATHOLE_SOURCE" -o /usr/local/bin/rathole ;;
    *) install -m 0755 "$RATHOLE_SOURCE" /usr/local/bin/rathole ;;
  esac
elif [ ! -x /usr/local/bin/rathole ]; then
  echo "Rathole binary is missing; pass RATHOLE_BINARY_OR_URL as argument 11." >&2
  exit 1
fi
chmod 0755 /usr/local/bin/edgebridge-agent /usr/local/bin/rathole
cat > /etc/edgebridge/agent.env <<EOF
EDGE_CONTROLLER_URL=$CONTROLLER_URL
EDGE_CONTROLLER_ENROLL_URL=$ENROLL_CONTROLLER_URL
EDGE_AGENT_ID=$AGENT_ID
EDGE_NODE_ID=$NODE_ID
EDGE_API_TOKEN=$API_TOKEN
RATHOLE_BINARY=/usr/local/bin/rathole
RATHOLE_REMOTE_ADDR=$REMOTE_ADDR
RATHOLE_TOKEN=$RATHOLE_TOKEN
RATHOLE_TRANSPORT=noise
RATHOLE_NOISE_REMOTE_PUBLIC_KEY=$NOISE_PUBLIC_KEY
EDGE_RUNTIME_DIR=/var/lib/edgebridge
EOF
chmod 0600 /etc/edgebridge/agent.env
if [ -n "${EDGE_TLS_CA_FILE:-}" ]; then printf 'EDGE_TLS_CA_FILE=%s\n' "$EDGE_TLS_CA_FILE" >> /etc/edgebridge/agent.env; fi
if [ -n "${EDGE_TLS_CLIENT_CERT_FILE:-}" ]; then printf 'EDGE_TLS_CLIENT_CERT_FILE=%s\n' "$EDGE_TLS_CLIENT_CERT_FILE" >> /etc/edgebridge/agent.env; fi
if [ -n "${EDGE_TLS_CLIENT_KEY_FILE:-}" ]; then printf 'EDGE_TLS_CLIENT_KEY_FILE=%s\n' "$EDGE_TLS_CLIENT_KEY_FILE" >> /etc/edgebridge/agent.env; fi
if [ -n "${EDGE_TLS_CLIENT_CERT_REQUIRED:-}" ]; then printf 'EDGE_TLS_CLIENT_CERT_REQUIRED=%s\n' "$EDGE_TLS_CLIENT_CERT_REQUIRED" >> /etc/edgebridge/agent.env; fi

if [ ! -f "$PROXMOX_ENV" ]; then
  echo "Missing $PROXMOX_ENV; create it with PROXMOX_TOKEN_ID and PROXMOX_TOKEN_SECRET." >&2
  exit 1
fi
# The Agent runs on the Proxmox node, so the local API endpoint is the safe
# default. A custom URL remains supported for split-management deployments.
PROXMOX_URL=$(awk -F= '/^PROXMOX_API_URL=/{print substr($0, index($0, "=")+1); exit}' "$PROXMOX_ENV")
if [ -z "$PROXMOX_URL" ]; then
  if grep -q '^PROXMOX_API_URL=' "$PROXMOX_ENV"; then
    sed -i 's#^PROXMOX_API_URL=.*#PROXMOX_API_URL=https://127.0.0.1:8006#' "$PROXMOX_ENV"
  else
    printf '%s\n' 'PROXMOX_API_URL=https://127.0.0.1:8006' >> "$PROXMOX_ENV"
  fi
  echo "PROXMOX_API_URL was not set; using https://127.0.0.1:8006."
fi
if [ "$PROXMOX_ENV" != "/etc/edgebridge/proxmox.env" ]; then
  install -m 0600 "$PROXMOX_ENV" /etc/edgebridge/proxmox.env
else
  chmod 0600 /etc/edgebridge/proxmox.env
fi
install -m 0644 "$(dirname "$0")/../systemd/edgebridge-agent.service" /etc/systemd/system/edgebridge-agent.service
systemctl daemon-reload
systemctl enable --now edgebridge-agent.service
echo 'EdgeBridge Agent installed and started.'
