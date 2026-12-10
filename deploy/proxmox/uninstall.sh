#!/bin/sh
set -eu
[ "$(id -u)" = 0 ] || exit 1
rm -f /usr/share/pve-manager/js/edgebridge-plugin.js
if [ -f /usr/share/pve-manager/index.html.tpl.edgebridge-backup ]; then cp -af /usr/share/pve-manager/index.html.tpl.edgebridge-backup /usr/share/pve-manager/index.html.tpl; fi
echo 'EdgeBridge Proxmox UI bridge removed.'
