# ADR-005: Proxmox integration uses the official API

Status: Accepted

EdgeBridge uses the official Proxmox REST API and an explicit management entry point. It does not patch Proxmox UI files or depend on an injected native tab for any critical operation. This keeps upgrades safe and permits the panel to run independently.

The UI may be linked from a bookmark or an officially supported integration point, but Inventory, validation and publishing must continue to work when Proxmox packages are upgraded.
