#!/bin/sh
set -eu

[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
HOST="${1:?Usage: enable-mtls.sh CONTROLLER_HOST [ENROLLMENT_TOKEN] [ENV_FILE]}"
TOKEN="${2:-}"
ENV_FILE="${3:-/home/edgebridge/edgebridge/.env.vps}"
ROOT="/opt/edgebridge/tls"
command -v openssl >/dev/null 2>&1 || { echo 'openssl is required.' >&2; exit 1; }
[ -f "$ENV_FILE" ] || { echo "Missing environment file: $ENV_FILE" >&2; exit 1; }

install -d -m 0700 "$ROOT"
umask 077
if [ ! -f "$ROOT/ca.key" ]; then
  openssl genrsa -out "$ROOT/ca.key" 4096
  openssl req -x509 -new -sha256 -days 3650 -key "$ROOT/ca.key" -out "$ROOT/ca.crt" -subj "/CN=EdgeBridge Agent CA"
fi
if [ ! -f "$ROOT/server.key" ]; then
  openssl genrsa -out "$ROOT/server.key" 2048
  openssl req -new -key "$ROOT/server.key" -out "$ROOT/server.csr" -subj "/CN=$HOST"
  printf 'subjectAltName=DNS:%s\nextendedKeyUsage=serverAuth\n' "$HOST" > "$ROOT/server.ext"
  openssl x509 -req -sha256 -days 825 -in "$ROOT/server.csr" -CA "$ROOT/ca.crt" -CAkey "$ROOT/ca.key" -CAcreateserial -out "$ROOT/server.crt" -extfile "$ROOT/server.ext"
  rm -f "$ROOT/server.csr" "$ROOT/server.ext" "$ROOT/ca.srl"
fi

set_env() {
  key="$1"; value="$2"
  if grep -q "^${key}=" "$ENV_FILE"; then
    sed -i "s#^${key}=.*#${key}=${value}#" "$ENV_FILE"
  else
    printf '%s=%s\n' "$key" "$value" >> "$ENV_FILE"
  fi
}
if [ -z "$TOKEN" ]; then
  TOKEN=$(openssl rand -hex 32)
fi
set_env EDGE_MTLS_ADDR '0.0.0.0:18443'
set_env EDGE_MTLS_CERT_FILE '/etc/edgebridge/tls/server.crt'
set_env EDGE_MTLS_KEY_FILE '/etc/edgebridge/tls/server.key'
set_env EDGE_MTLS_CA_FILE '/etc/edgebridge/tls/ca.crt'
set_env EDGE_AGENT_ENROLL_TOKEN "$TOKEN"
chmod 0600 "$ENV_FILE" "$ROOT/ca.key" "$ROOT/server.key"

cd "$(dirname "$ENV_FILE")"
COMPOSE="$(pwd)/deploy/compose/docker-compose.vps.yml"
docker compose --env-file "$ENV_FILE" -f "$COMPOSE" up -d controller
echo "mTLS listener enabled on ${HOST}:18443."
echo "Use EDGE_CONTROLLER_ENROLL_URL for the public HTTPS enrollment endpoint."
