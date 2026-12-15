#!/bin/sh
set -eu

[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
PUBLIC_IP="${1:?Usage: install.sh PUBLIC_IP RATHOLE_TOKEN [CLOUDFLARE_API_TOKEN] [ACME_EMAIL]}"
TOKEN="${2:?Usage: install.sh PUBLIC_IP RATHOLE_TOKEN [CLOUDFLARE_API_TOKEN] [ACME_EMAIL]}"
CF_TOKEN="${3:-${CLOUDFLARE_API_TOKEN:-}}"
ACME_EMAIL_VALUE="${4:-${ACME_EMAIL:-}}"
CONTROLLER_HOST="${5:-${EDGEBRIDGE_CONTROLLER_HOST:-}}"
command -v docker >/dev/null 2>&1 || { echo 'Docker is required; install Docker first.' >&2; exit 1; }

ROOT=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
COMPOSE="${ROOT}/deploy/compose/docker-compose.vps.yml"
ENV_FILE="${EDGE_VPS_ENV_FILE:-${ROOT}/.env.vps}"
[ -f "$COMPOSE" ] || { echo "Run this script from an EdgeBridge checkout." >&2; exit 1; }

install -d -m 0750 /opt/edgebridge/runtime
install -m 0755 "$(dirname "$0")/edgebridge-caddy-sync.sh" /usr/local/sbin/edgebridge-caddy-sync
install -m 0644 "$(dirname "$0")/../systemd/edgebridge-caddy-sync.service" /etc/systemd/system/edgebridge-caddy-sync.service
install -m 0644 "$(dirname "$0")/../systemd/edgebridge-caddy-sync.path" /etc/systemd/system/edgebridge-caddy-sync.path
if [ -n "$CONTROLLER_HOST" ]; then
  printf 'EDGEBRIDGE_CONTROLLER_HOST=%s\n' "$CONTROLLER_HOST" > /etc/default/edgebridge-caddy-sync
  chmod 0600 /etc/default/edgebridge-caddy-sync
fi

# Build the pinned Controller image locally. The image contains the matching
# Rathole binary, so a new Noise keypair is generated only for a new install.
PRIVATE_KEY=""
PUBLIC_KEY=""
if [ -f "$ENV_FILE" ]; then
  PRIVATE_KEY=$(awk -F= '/^RATHOLE_NOISE_PRIVATE_KEY=/{print substr($0, index($0, "=")+1)}' "$ENV_FILE")
  PUBLIC_KEY=$(awk -F= '/^RATHOLE_NOISE_PUBLIC_KEY=/{print substr($0, index($0, "=")+1)}' "$ENV_FILE")
else
  docker compose -f "$COMPOSE" build controller
  KEY_OUTPUT=$(docker run --rm --entrypoint /usr/local/bin/rathole compose-controller:latest --genkey)
  PRIVATE_KEY=$(printf '%s\n' "$KEY_OUTPUT" | awk '/Private Key:/{getline; print}')
  PUBLIC_KEY=$(printf '%s\n' "$KEY_OUTPUT" | awk '/Public Key:/{getline; print}')
  [ -n "$PRIVATE_KEY" ] && [ -n "$PUBLIC_KEY" ] || { echo 'Could not generate Rathole Noise keypair.' >&2; exit 1; }
fi

CADDY_CONTAINER="${EDGEBRIDGE_CADDY_CONTAINER:-divannameh-proxy-1}"
CADDY_UPSTREAM_HOST="${CADDY_UPSTREAM_HOST:-}"
if [ -z "$CADDY_UPSTREAM_HOST" ]; then
  CADDY_UPSTREAM_HOST=$(docker inspect "$CADDY_CONTAINER" --format '{{range .NetworkSettings.Networks}}{{.Gateway}}{{end}}' 2>/dev/null || true)
fi
CADDY_UPSTREAM_HOST="${CADDY_UPSTREAM_HOST:-172.17.0.1}"

umask 077
if [ ! -f "$ENV_FILE" ]; then
  API_TOKEN=$(openssl rand -hex 32 2>/dev/null || od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  SETTINGS_ENCRYPTION_KEY=$(openssl rand -base64 32 2>/dev/null | tr -d '\n' || od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  DB_PASSWORD=$(openssl rand -hex 32 2>/dev/null || od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
  ADMIN_PASSWORD=$(openssl rand -base64 32 2>/dev/null | tr -dc 'A-Za-z0-9' | cut -c1-32 || true)
  [ -n "$ADMIN_PASSWORD" ] || ADMIN_PASSWORD="$API_TOKEN"
  cat > "$ENV_FILE" <<EOF
EDGE_PUBLIC_IP=$PUBLIC_IP
EDGE_API_TOKEN=$API_TOKEN
EDGE_SETTINGS_ENCRYPTION_KEY=$SETTINGS_ENCRYPTION_KEY
EDGE_DB_PASSWORD=$DB_PASSWORD
EDGE_ADMIN_USER=admin
EDGE_ADMIN_PASSWORD=$ADMIN_PASSWORD
RATHOLE_TOKEN=$TOKEN
RATHOLE_TRANSPORT=noise
RATHOLE_NOISE_PRIVATE_KEY=$PRIVATE_KEY
RATHOLE_NOISE_PUBLIC_KEY=$PUBLIC_KEY
CADDY_UPSTREAM_HOST=$CADDY_UPSTREAM_HOST
CLOUDFLARE_API_TOKEN=$CF_TOKEN
ACME_EMAIL=$ACME_EMAIL_VALUE
EOF
else
  echo "Using existing secret environment: $ENV_FILE"
fi
chmod 0600 "$ENV_FILE"

docker rm -f edgebridge-rathole-server >/dev/null 2>&1 || true
docker compose --env-file "$ENV_FILE" -f "$COMPOSE" up -d
systemctl daemon-reload
systemctl enable --now edgebridge-caddy-sync.path

echo "EdgeBridge Controller and Rathole Server are running on ${PUBLIC_IP}."
if [ -n "$PUBLIC_KEY" ]; then
  echo "Rathole Noise public key for the Proxmox Agent: ${PUBLIC_KEY}"
else
  echo "Rathole Noise key already existed; keeping the previously distributed public key."
fi
echo "Existing Nginx/Caddy containers were not stopped or replaced."
