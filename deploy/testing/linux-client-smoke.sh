#!/bin/sh
set -eu

# Run this harness on the Proxmox node as root. It never prints credential
# values; it borrows the existing Agent environment only for this short test.
CTID="${1:?Usage: linux-client-smoke.sh CTID AGENT_BINARY_ON_PVE}"
AGENT_SOURCE="${2:?Usage: linux-client-smoke.sh CTID AGENT_BINARY_ON_PVE}"
TEST_SERVICE="${3:-}"
ENV_FILE="${EDGE_AGENT_ENV_FILE:-/etc/edgebridge/agent.env}"
PROXMOX_ENV_FILE="${EDGE_PROXMOX_ENV_FILE:-/etc/edgebridge/proxmox.env}"
TEST_AGENT_ID="edgebridge-ct${CTID}-linux-smoke"
TEST_NODE_ID="edgebridge-ct${CTID}"
CT_AGENT="/tmp/edgebridge-agent-linux-smoke"
CT_LOG="/tmp/edgebridge-linux-smoke.log"
CT_PID="/tmp/edgebridge-linux-smoke.pid"

if [ "${CLEANUP_ONLY:-0}" = 1 ]; then
  pct exec "$CTID" -- sh -c "if [ -f '$CT_PID' ]; then kill \$(cat '$CT_PID') 2>/dev/null || true; fi; rm -f '$CT_AGENT' '$CT_LOG' '$CT_PID'" >/dev/null 2>&1 || true
  rm -f "$AGENT_SOURCE" "$0"
  exit 0
fi

[ "$(id -u)" = 0 ] || { echo 'Run as root on the Proxmox node.' >&2; exit 1; }
[ -r "$AGENT_SOURCE" ] || { echo "Missing Agent binary: $AGENT_SOURCE" >&2; exit 1; }
[ -r "$ENV_FILE" ] || { echo "Missing Agent environment: $ENV_FILE" >&2; exit 1; }

set -a
. "$ENV_FILE"
[ -r "$PROXMOX_ENV_FILE" ] && . "$PROXMOX_ENV_FILE"
set +a

: "${EDGE_CONTROLLER_URL:?EDGE_CONTROLLER_URL is required}"
: "${EDGE_API_TOKEN:?EDGE_API_TOKEN is required}"

cleanup() {
  [ "${KEEP_ARTIFACTS:-0}" = 1 ] && return 0
  pct exec "$CTID" -- sh -c "if [ -f '$CT_PID' ]; then kill \$(cat '$CT_PID') 2>/dev/null || true; fi; rm -f '$CT_AGENT' '$CT_LOG' '$CT_PID'" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

pct status "$CTID" | grep -q 'status: running' || { echo "CT $CTID is not running." >&2; exit 1; }
pct push "$CTID" "$AGENT_SOURCE" "$CT_AGENT" >/dev/null
pct exec "$CTID" -- chmod 0755 "$CT_AGENT"
pct exec "$CTID" -- sh -c "nohup env EDGE_CONTROLLER_URL='$EDGE_CONTROLLER_URL' EDGE_API_TOKEN='$EDGE_API_TOKEN' EDGE_AGENT_ID='$TEST_AGENT_ID' EDGE_NODE_ID='$TEST_NODE_ID' EDGE_CLIENT_PLATFORM=linux EDGE_RUNTIME_DIR=/tmp/edgebridge-linux-smoke '$CT_AGENT' >'$CT_LOG' 2>&1 & echo \$! >'$CT_PID'"

verified=0
i=1
while [ "$i" -le 30 ]; do
  if curl -fsS -H "Authorization: Bearer $EDGE_API_TOKEN" "$EDGE_CONTROLLER_URL/api/v1/agents" 2>/dev/null | grep -q "$TEST_AGENT_ID"; then
    verified=1
    break
  fi
  sleep 1
  i=$((i + 1))
done
[ "$verified" = 1 ] || { echo 'Linux CT Agent heartbeat/inventory was not observed.' >&2; exit 1; }
if [ -n "$TEST_SERVICE" ]; then
  curl -fsS -X POST -H "Authorization: Bearer $EDGE_API_TOKEN" -H 'Content-Type: application/json' \
    -d '{"action":"restart"}' \
    "$EDGE_CONTROLLER_URL/api/v1/agents/$TEST_AGENT_ID/host-services/$TEST_SERVICE/action" >/dev/null
  i=1
  while [ "$i" -le 15 ]; do
    if pct exec "$CTID" systemctl is-active "$TEST_SERVICE" >/dev/null 2>&1; then
      echo "Linux CT lifecycle smoke passed for $TEST_SERVICE."
      exit 0
    fi
    sleep 1
    i=$((i + 1))
  done
  echo "Linux CT lifecycle action did not leave $TEST_SERVICE active." >&2
  exit 1
fi
echo "Linux CT Agent smoke passed for CT $CTID."
