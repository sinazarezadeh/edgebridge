#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || exit 1
docker rm -f edgebridge-rathole-server >/dev/null 2>&1 || true
rm -rf /opt/edgebridge
echo 'EdgeBridge VPS components removed.'
