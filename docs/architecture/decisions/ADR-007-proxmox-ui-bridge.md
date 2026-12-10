# ADR-007: Proxmox panel integration

## Decision

EdgeBridge ships a small, reversible Proxmox UI bridge which opens the
Controller UI from the native PVE panel. The Controller still uses the
official Proxmox REST API for inventory and lifecycle decisions.

## Context

Proxmox VE currently does not expose a stable third-party web UI extension
hook. A native menu entry therefore requires a managed overlay in the PVE web
template. The installer keeps a backup and the uninstall script restores it.

## Consequences

- The bridge is opt-in and isolated from Proxmox API/storage internals.
- A PVE manager upgrade may require re-running the installer.
- The project must not claim this is an official Proxmox plugin API.
- Removing the bridge does not remove EdgeBridge services or guest state.
