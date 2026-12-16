# EdgeBridge installation

## 1. Prepare the VPS

Keep the current web server on ports 80/443. Rathole uses TCP port 2333 and
the public service ports selected by EdgeBridge. Allow only the required ports
in the VPS firewall.

```sh
sudo sh deploy/vps/install.sh <VPS_PUBLIC_IP> '<LONG_RATHOLE_TOKEN>'
```

The installer prepares the Controller-owned Rathole runtime and installs a
host synchronizer for the existing Caddy container. It does not stop or replace
Nginx/Caddy. Set `CADDY_UPSTREAM_HOST` to the existing Caddy container's Docker
bridge gateway before starting the VPS compose stack.

## 2. Install the Proxmox Agent and panel bridge

The current Proxmox VE web UI does not expose a stable third-party UI plugin
hook. The bridge is therefore an explicit, reversible overlay installer: it
adds one managed script tag to `index.html.tpl`, keeps a backup, and provides
an uninstall script. This is intentionally isolated from Proxmox API and
storage files.

```sh
sudo sh deploy/proxmox/install-agent.sh /tmp/edgebridge-agent \
  https://controller.example.com pve-h-s1 h-s1 \
  '<EDGE_API_TOKEN>' vps.example.com:2333 '<RATHOLE_TOKEN>' '<NOISE_PUBLIC_KEY>' \
  /etc/edgebridge/proxmox.env https://controller.example.com \
  /tmp/rathole
sudo sh deploy/proxmox/install.sh https://controller.example.com
```

The Agent runs on the Proxmox node and uses `https://127.0.0.1:8006` when
`PROXMOX_API_URL` is absent or empty. The Proxmox token ID and secret are still
required in the environment file; a custom API URL remains supported for a
split-management deployment. Argument 11 may be a local Rathole binary or an
HTTPS download URL. If it is omitted, `/usr/local/bin/rathole` must already
exist and be executable.

For a remote Controller, use its HTTPS URL. Reload the browser with Ctrl+F5.

### Optional Agent mTLS

To enable a separate client-certificate listener without changing the panel
listener, run on the VPS:

```sh
sudo sh deploy/vps/enable-mtls.sh controller.example.com
```

Use the public HTTPS panel URL as `EDGE_CONTROLLER_ENROLL_URL`, and the mTLS
URL (for example `https://controller.example.com:18443`) as
`EDGE_CONTROLLER_URL` when installing the Agent. Set `EDGE_TLS_CA_FILE`,
`EDGE_TLS_CLIENT_CERT_FILE`, `EDGE_TLS_CLIENT_KEY_FILE`, and
`EDGE_TLS_CLIENT_CERT_REQUIRED=true` in the installer environment. The first
enrollment uses the public URL; subsequent Agent traffic uses the mTLS URL.

## 3. Controller configuration

Set these values in a secret environment file, never in Git:

```env
EDGE_DATABASE_URL=postgres://...
EDGE_DB_PASSWORD=<generated-by-vps-installer>
EDGE_SETTINGS_ENCRYPTION_KEY=<generated-by-vps-installer>
EDGE_API_TOKEN=...
PROXMOX_API_URL=https://127.0.0.1:8006
PROXMOX_TOKEN_ID=...
PROXMOX_TOKEN_SECRET=...
RATHOLE_REMOTE_ADDR=vps.example.com:2333
RATHOLE_TOKEN=...
RATHOLE_TRANSPORT=noise
RATHOLE_NOISE_PRIVATE_KEY=... # VPS only
CADDY_UPSTREAM_HOST=172.21.0.1
ACME_EMAIL=admin@example.com
CLOUDFLARE_API_TOKEN=...
CLOUDFLARE_ZONE_ID=...
```

The Cloudflare token needs only zone-scoped DNS read/edit access. Noise uses a
Rathole X25519 server key; copy only its public key into the Agent environment
as `RATHOLE_NOISE_REMOTE_PUBLIC_KEY`. For wildcard certificates, configure a
DNS-01-capable ACME provider and store the resulting certificate/key on the
VPS. Do not send private keys through the browser API.

Integration settings are encrypted with AES-256-GCM before being written to
the runtime volume. To rotate the settings key, temporarily set the new value
in `EDGE_SETTINGS_ENCRYPTION_KEY` and the old value in
`EDGE_SETTINGS_ENCRYPTION_KEY_PREVIOUS`, restart the Controller once, then
remove the previous-key variable and restart again.

## 4. Publish a service

Open EdgeBridge from the Proxmox panel, choose a VM or CT, select its guest
port, optionally choose a public input port, choose ACME/wildcard TLS, enable
encrypted tunnel transport, create a draft, and publish it. If a public input
port is supplied, that is direct-port mode: for example `8096 -> 8096` is
reached as `http://host.example:8096/` and does not create a Caddy/443 route.
Use a DNS-only record for direct custom ports; Cloudflare proxy does not
support arbitrary ports. Leave the public input port empty to use hostname
reverse-proxy mode on HTTPS/443. The Controller
resolves the selected guest through the Proxmox API and records the operation
in Jobs and Audit Logs.

## Upgrade and rollback

```sh
git pull --ff-only
sudo sh deploy/vps/update.sh
```

The VPS updater rebuilds and replaces only the Controller container, verifies
its health endpoint, and checks that an already-active Nginx service stayed
active. PostgreSQL, the host web server, and unrelated containers are not
restarted. Set `EDGE_VPS_ENV_FILE` when the secret environment file is outside
the checkout.

Release assets are served by the Controller from `/releases/` and stored on the
VPS at `/opt/edgebridge/releases`. Keep this directory read-only to the
Controller and upload only versioned, checksum-verified artifacts.

The Proxmox overlay can be re-applied after a PVE manager upgrade. To remove
the overlay, run `deploy/proxmox/uninstall.sh`; this restores the installer
backup when present.
