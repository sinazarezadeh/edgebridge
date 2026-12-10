# EdgeBridge installation

## 1. Prepare the VPS

Keep the current web server on ports 80/443. Rathole uses TCP port 2333 and
the public service ports selected by EdgeBridge. Allow only the required ports
in the VPS firewall.

```sh
sudo sh deploy/vps/install.sh <VPS_PUBLIC_IP> '<LONG_RATHOLE_TOKEN>'
```

The installer is idempotent for the EdgeBridge container. It does not stop or
replace Nginx. Use the uninstall script only when the tunnel server is no
longer needed.

## 2. Install the Proxmox panel bridge

The current Proxmox VE web UI does not expose a stable third-party UI plugin
hook. The bridge is therefore an explicit, reversible overlay installer: it
adds one managed script tag to `index.html.tpl`, keeps a backup, and provides
an uninstall script. This is intentionally isolated from Proxmox API and
storage files.

```sh
sudo sh deploy/proxmox/install.sh http://127.0.0.1:8080
```

For a remote Controller, use its HTTPS URL. Reload the browser with Ctrl+F5.

## 3. Controller configuration

Set these values in a secret environment file, never in Git:

```env
EDGE_DATABASE_URL=postgres://...
EDGE_API_TOKEN=...
PROXMOX_API_URL=https://127.0.0.1:8006
PROXMOX_TOKEN_ID=...
PROXMOX_TOKEN_SECRET=...
RATHOLE_REMOTE_ADDR=vps.example.com:2333
RATHOLE_TOKEN=...
CLOUDFLARE_API_TOKEN=...
CLOUDFLARE_ZONE_ID=...
```

The Cloudflare token needs only zone-scoped DNS read/edit access. For wildcard
certificates, configure a DNS-01-capable ACME provider and store the resulting
certificate/key on the VPS. Do not send private keys through the browser API.

## 4. Publish a service

Open EdgeBridge from the Proxmox panel, choose a VM or CT, select its guest
port, optionally choose a public input port, choose ACME/wildcard TLS, enable
encrypted tunnel transport, create a draft, and publish it. The Controller
resolves the selected guest through the Proxmox API and records the operation
in Jobs and Audit Logs.

## Upgrade and rollback

```sh
git pull --ff-only
docker compose -f deploy/compose/docker-compose.yml up -d --build
```

The Proxmox overlay can be re-applied after a PVE manager upgrade. To remove
the overlay, run `deploy/proxmox/uninstall.sh`; this restores the installer
backup when present.
