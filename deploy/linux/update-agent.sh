#!/bin/sh
set -eu

[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
SOURCE="${1:?Usage: update-agent.sh AGENT_BINARY_OR_URL [SHA256]}"
EXPECTED="$(printf '%s' "${2:-}" | tr '[:upper:]' '[:lower:]')"
TARGET=/usr/local/bin/edgebridge-agent
TMP="$(mktemp /tmp/edgebridge-agent.XXXXXX)"
BACKUP="${TARGET}.bak.$(date +%Y%m%d%H%M%S)"
trap 'rm -f "$TMP"' EXIT

case "$SOURCE" in
  http://*|https://*) curl -fsSL "$SOURCE" -o "$TMP" ;;
  *) install -m 0755 "$SOURCE" "$TMP" ;;
esac
if [ -n "$EXPECTED" ]; then
  ACTUAL="$(sha256sum "$TMP" | awk '{print $1}')"
  [ "$ACTUAL" = "$EXPECTED" ] || { echo 'SHA-256 mismatch.' >&2; exit 1; }
fi
chmod 0755 "$TMP"
install -m 0755 "$TARGET" "$BACKUP"
install -m 0755 "$TMP" "$TARGET"
if ! systemctl restart edgebridge-agent.service; then
  install -m 0755 "$BACKUP" "$TARGET"
  systemctl restart edgebridge-agent.service || true
  echo 'Agent restart failed; previous binary restored.' >&2
  exit 1
fi
echo "EdgeBridge Linux Agent updated; backup: $BACKUP"
