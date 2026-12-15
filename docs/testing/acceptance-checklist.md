# EdgeBridge acceptance checklist

This is the release gate for the current MVP. `PASS` means a repeatable test
or runtime observation exists; `PENDING` must not be described as complete.

## Build and repository

- [x] Go unit tests: `go test ./...`
- [x] Race/vet/build workflow exists in `.github/workflows/ci.yml`
- [x] Frontend production build: `apps/web/npm run build`
- [x] Controller and Agent build for `GOAMD64=v1`
- [x] Agent cross-build for Windows amd64 and local-host inventory unit test
- [x] MIT license, install scripts and GitHub repository are present
- [x] GitHub Actions cross-build artifacts and tag-based release packaging are defined
- [x] Docker Compose VPS deployment and PostgreSQL healthcheck are present

## Controller and API

- [x] Health endpoint returns `{"status":"ok"}` on the deployed VPS
- [x] Safe VPS updater exercised on the deployed host; Controller rebuilt without restarting PostgreSQL or Nginx
- [x] Bearer login and admin/operator/viewer token paths exist
- [x] Service states include Draft, Provisioning, Active, Suspended, Failed and Deleted
- [x] Publish is asynchronous and records Jobs/Audit events
- [x] Delete removes the tunnel, proxy route and owned DNS record
- [x] Direct-port mode skips Caddy/443 when `in_port` is explicit
- [x] Proxy mode uses Caddy when `in_port` is empty
- [x] Explicit service update endpoint resets the service to Draft
- [x] Service editor exposes routing, public/guest ports and public/tunnel TLS settings
- [x] Custom certificate API validates matching PEM/key pairs and keeps private keys out of responses
- [x] Full RBAC authorization matrix tested for every authenticated mutating endpoint
- [x] Viewer/operator guards cover all Agent mutations and integration-settings writes
- [x] `Idempotency-Key` replay behavior implemented, hashed at rest, and unit tested
- [x] PostgreSQL persistence for idempotency records across Controller restarts
- [x] Per-client rate limiting and `X-Request-ID` correlation headers with unit tests
- [x] AES-256-GCM encrypted settings at rest with previous-key rotation support and unit tests

## Proxmox and Agent

- [x] Proxmox REST API adapter uses the official API, not Proxmox core patching
- [x] LXC inventory and IP discovery exercised on the test node
- [x] QEMU Guest Agent IP discovery code and unit test exist
- [x] Agent heartbeat and inventory reporting observed on the test node
- [x] Agent-to-Controller HTTPS endpoint verified from the Proxmox node
- [x] Agent systemd restart recovery is defined
- [x] Proxmox panel bridge installer is reversible
- [x] Connected Clients view reports platform, heartbeat, status and inventory
- [x] Linux and Windows client inventory reports the local host's discovered services (read-only)
- [x] Linux and Windows Agent installers include the Rathole binary input
- [x] Proxmox Agent installer accepts and installs a Rathole binary or HTTPS URL
- [x] Linux and Windows Agent update scripts verify an optional SHA-256 and keep a rollback copy
- [x] Allow-listed Linux/Windows service lifecycle API (start/stop/restart) with Agent execution guards and unit tests
- [x] Isolated live Linux Agent smoke test: inventory, restart action, PostgreSQL report, checksum update and rollback-capable restart
- [x] Separate live Linux CT smoke: CT100 Agent log recorded heartbeat and inventory reports without restarting Jellyfin
- [x] Separate live Linux CT lifecycle smoke: disposable `edgebridge-smoke.service` was restarted through the Controller API and remained active
- [x] Isolated live Windows Agent smoke test: HTTPS heartbeat and `sc.exe` service inventory (345 services observed)
- [ ] Live Linux/Windows service lifecycle action and update orchestration test on separate hosts
- [ ] Live Linux client installation and service-route test on a separate host
- [ ] Live Windows client installation and service-route test on a separate host
- [ ] QEMU VM end-to-end publish test on a real VM
- [ ] Agent mTLS enrollment/renewal test through the deployed Controller
- [ ] Multi-node inventory and failover test
- [x] Oldest target Proxmox CPU/Rathole binary test (Intel Atom D525, live Agent and Rathole)

## Rathole and networking

- [x] Rathole is isolated behind TunnelProvider rather than mixed into DNS/proxy code
- [x] Noise transport configuration is generated and matching keys are deployed
- [x] Rathole server/client processes observed on VPS and Proxmox
- [x] Direct TCP mapping `8096 -> 8096` was verified against CT100
- [x] Direct-port DNS record is DNS-only when a non-Cloudflare port is used
- [x] Cloudflare proxy is automatically limited to Cloudflare-supported ports
- [x] Certificates menu supports custom certificate inventory, upload and safe deletion
- [x] Caddy upstream Host compatibility is covered for guests such as Jellyfin
- [ ] Reboot VPS and verify automatic tunnel recovery
- [ ] Reboot Proxmox node and verify automatic tunnel recovery
- [x] Controller container restart recovery: persisted service state, Rathole server and a direct guest port were verified
- [x] Process supervisor start/duplicate/stop/reap recovery unit test
- [x] Port collision allocator rejects duplicate public ports
- [ ] Network interruption and reconciliation test

## DNS and TLS

- [x] Cloudflare DNS A-record create/update/delete adapter exists
- [x] Zone import endpoint is routed and returns HTTP 200 with a valid token
- [x] Domain picker supports selecting individual imported zones
- [x] Account mode supports zone discovery by Account ID when the token is scoped to All zones
- [x] Zone import follows Cloudflare pagination (unit-tested with multiple pages)
- [x] Single-zone mode remains supported for least-privilege deployments
- [ ] Cloudflare token with All zones + Zone Read + DNS Edit tested against two real zones
- [ ] Live ACME HTTP-01 certificate issuance and renewal
- [ ] Live wildcard DNS-01 issuance and renewal with configured ACME email
- [ ] DNS conflict/ownership marker behavior tested against an externally-owned record

## UI and usability

- [x] Dark-first responsive layout with Overview, Services, Domains and Connections
- [x] Loading/error states and compact frontend bundle
- [x] Service delete, domain delete and Cloudflare zone import controls
- [x] Guest target port is explicitly separate from public port
- [x] Existing connection state is shown without returning secrets
- [ ] Browser matrix: Chrome, Edge and mobile viewport
- [ ] Accessibility keyboard/focus pass
- [ ] Visual regression screenshots at desktop/tablet/mobile widths
- [x] Jobs and Audit Logs have dedicated UI views

## Release decision

The product is not release-complete while any `PENDING` item is required by the
deployment being claimed. The current verified scope is the VPS Controller,
Proxmox Agent/LXC path, Noise Rathole transport, Cloudflare single-zone path,
direct custom-port path, and the redesigned management panel. QEMU, live ACME,
multi-zone account permissions, recovery testing and production secret storage
remain explicit release gates.
