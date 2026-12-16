# EdgeBridge

Open-source Proxmox VM/LXC service publishing through a VPS tunnel, with a
Proxmox-panel bridge, DNS automation, selectable ports, and encrypted tunnel
transport.

## Product architecture

EdgeBridge has three parts:

1. The Controller runs on the VPS. It receives inventory and desired state from
   the Proxmox Agent and exposes the embedded management UI.
2. The Proxmox UI bridge adds an EdgeBridge button to the native PVE web panel.
   It opens the Controller UI in the same operational workflow; it does not
   patch Proxmox API or storage internals.
3. The VPS installer runs Rathole Server beside the existing Nginx/Caddy. Each
   selected VM/CT is represented by a separate tunnel service and can use a
   different public input port and guest output port.

## Fast installation

On the VPS (Nginx on 80/443 is left running):

```sh
sudo sh deploy/vps/install.sh 203.0.113.10 'replace-with-a-long-random-token'
```

On the Proxmox node, install the Agent and then the panel bridge:

```sh
sudo sh deploy/proxmox/install-agent.sh /path/to/edgebridge-agent \
  https://vps.example.com:18081 pve-h-s1 h-s1 '<EDGE_API_TOKEN>' \
  vps.example.com:2333 '<RATHOLE_TOKEN>' '<NOISE_PUBLIC_KEY>' \
  /etc/edgebridge/proxmox.env https://vps.example.com:18081 /path/to/rathole
sudo sh deploy/proxmox/install.sh https://vps.example.com:18081
```

Then start the Controller with PostgreSQL and open the native Proxmox panel.
The EdgeBridge button appears in the lower-right corner. For a remote
Controller, pass its HTTPS URL to the Proxmox installer.

The complete production checklist is in [the installation guide](docs/deployment/install.md).
For an existing VPS checkout, run `git pull --ff-only` followed by
`sudo sh deploy/vps/update.sh`; it rebuilds only the Controller and checks that
Nginx stayed active.

Tagged releases publish Linux Controller/Agent and Windows Agent binaries,
installer scripts, documentation, and `SHA256SUMS` automatically through GitHub
Actions. Download the matching release archive from the repository's Releases
page instead of building binaries manually.

GitHub Actions is not required: the same release path is also defined for
GitLab CI in [.gitlab-ci.yml](.gitlab-ci.yml), with setup instructions in the
[GitLab release guide](docs/deployment/gitlab-release.md).

## Run locally

```powershell
go test ./...
go run ./apps/controller
```

On a Unix-like development host, `make verify` runs the repeatable local gate:
Go tests, vet, frontend build, and Linux/Windows Agent cross-builds.

Open http://localhost:8080. The controller starts with an in-memory store for local development. PostgreSQL is included in `deploy/compose/docker-compose.yml` and the schema is in `apps/controller/migrations`.

For a protected local instance, set `EDGE_API_TOKEN`, `EDGE_ADMIN_USER`, and `EDGE_ADMIN_PASSWORD`. The login endpoint returns the configured bearer token; all API endpoints except health and login then require it. Compose sets `EDGE_DATABASE_URL` and uses PostgreSQL automatically.

For mTLS, configure `EDGE_TLS_CERT_FILE`, `EDGE_TLS_KEY_FILE`, and `EDGE_TLS_CA_FILE` on the Controller. Configure the matching CA and client certificate files on the Agent with `EDGE_TLS_CA_FILE`, `EDGE_TLS_CLIENT_CERT_FILE`, and `EDGE_TLS_CLIENT_KEY_FILE`.

When `EDGE_AGENT_ENROLL_TOKEN` is set, the Agent enrolls automatically if its certificate is missing or has less than 24 hours remaining, then checks for renewal every six hours.

Cloudflare must use a zone-scoped token with `Zone:Read` and `DNS:Edit` only; see [the token guide](docs/deployment/cloudflare-token.md). Proxmox is integrated through its official API and no Proxmox files are patched.

## Layout

- `apps/controller`: REST API and reconciliation core
- `apps/agent`: node agent heartbeat client
- `apps/web`: React + TypeScript UI source, with a dependency-free fallback served by the controller
- `docs/api/openapi.yaml`: API contract
- `deploy/compose`: local infrastructure

The Docker Controller image builds the React frontend and serves its production output. Local `go run` uses the dependency-free fallback in `apps/web/public`.

The VPS compose deployment writes generated Caddy routes to `/opt/edgebridge/runtime`.
The host `edgebridge-caddy-sync` unit merges those routes into the existing Caddy
container through `caddy reload`; the existing web container is not stopped.
Set `CADDY_UPSTREAM_HOST` to the Docker bridge gateway used by that Caddy
container (for example `172.21.0.1`).

The service form supports VM/CT selection, `in_port` (public input), `out_port`
(guest output), encrypted Noise tunnel transport, automatic HTTPS through the
existing Caddy instance, and Cloudflare DNS-01 wildcard certificates. Set
`ACME_EMAIL`; private keys stay on the VPS.

## Security baseline

The API is intentionally local-development friendly. Before production use,
enable mTLS for agents, use PostgreSQL, configure authentication/RBAC, rotate
all bootstrap tokens, and provide real Proxmox, DNS, tunnel and proxy adapters.
