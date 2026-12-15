#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || { echo 'Run as root.' >&2; exit 1; }
CONTROLLER_URL="${1:-http://127.0.0.1:8080}"
PVE_TEMPLATE=/usr/share/pve-manager/index.html.tpl
PLUGIN_DIR=/usr/share/pve-manager/js
[ -f "$PVE_TEMPLATE" ] || { echo "Not a Proxmox VE node: $PVE_TEMPLATE missing" >&2; exit 1; }
install -d -m 0755 "$PLUGIN_DIR"
sed "s#__EDGEBRIDGE_CONTROLLER_URL__#$CONTROLLER_URL#g" "$(dirname "$0")/edgebridge-plugin.js" > "$PLUGIN_DIR/edgebridge-plugin.js.tmp"
install -m 0644 "$PLUGIN_DIR/edgebridge-plugin.js.tmp" "$PLUGIN_DIR/edgebridge-plugin.js"
rm -f "$PLUGIN_DIR/edgebridge-plugin.js.tmp"
chmod 0644 "$PLUGIN_DIR/edgebridge-plugin.js"
if ! grep -q 'edgebridge-plugin.js' "$PVE_TEMPLATE"; then
  cp -a "$PVE_TEMPLATE" "$PVE_TEMPLATE.edgebridge-backup"
  sed -i '/<head>/a <script type="text/javascript" src="/pve2/js/edgebridge-plugin.js"></script>' "$PVE_TEMPLATE"
fi
echo "EdgeBridge Proxmox UI bridge installed. Reload the browser with Ctrl+F5."
