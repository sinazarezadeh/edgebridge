# Product implementation status

Implemented in this repository:

- Go Controller process with versioned service and agent endpoints.
- Service lifecycle states: Draft, Provisioning, Active, Suspended and Deleted.
- Idempotent-shaped lifecycle boundary and asynchronous reconciliation hook.
- Development web panel for creating, listing and publishing services.
- Agent heartbeat client.
- Repository and external-provider ports for PostgreSQL, Proxmox, Cloudflare, Rathole and Caddy adapters.
- PostgreSQL schema migration and Docker Compose development environment.
- OpenAPI starter contract and automated controller tests.
- Optional bearer-token authentication and administrator login endpoint.
- PostgreSQL repository selected through `EDGE_DATABASE_URL`, with startup schema creation.
- Proxmox REST inventory adapter and `/api/v1/inventory` endpoint.
- Best-effort Guest IP discovery through QEMU Guest Agent and LXC interfaces.
- Hardened systemd unit for Agent restart recovery.
- Optional HTTPS with mutual TLS verification for Controller-Agent transport.
- CSR-based Agent enrollment with 90-day client certificates.
- Agent-side certificate renewal before expiry with six-hour rotation checks.
- Token-based RBAC for Admin, Operator and Viewer roles.
- Architecture decisions documenting official Proxmox API use, scoped Cloudflare DNS permissions and Rathole subsystem isolation.
- Legacy CPU build/test matrix and GOAMD64=v1 build script.
- React + TypeScript frontend with Vite production build and Docker integration.
- GitHub Actions CI for Go race tests, vet, GOAMD64=v1 baseline and frontend build.
- Makefile and Taskfile developer commands aligned with CI.
- Compose PostgreSQL healthcheck and shared runtime volume for generated proxy/tunnel configuration.
- PostgreSQL-backed Job repository for publish status recovery after restart.
- Validated Caddy route and Rathole route configuration generators.
- Cloudflare DNS A-record adapter with update and ownership-safe delete operations.
- Publish pipeline with ordered tunnel/proxy/DNS stages, job tracking and rollback on failure.
- Caddy aggregate configuration plus a host synchronizer that reloads the
  existing Caddy container without stopping it.
- Rathole Client/Server configuration, authenticated Noise transport, direct
  process supervision, and startup reconciliation of active services.

Productized in this revision:

- Proxmox-panel bridge installer with reversible managed overlay.
- VM/LXC selection in the UI from Proxmox inventory.
- Independent public input and guest output ports.
- Encrypted Noise tunnel transport configured between VPS and Proxmox.
- VPS and Proxmox install/uninstall scripts plus open-source MIT license.
- GitHub Actions, GitHub repository publication, and installation guide.
- Dark-first responsive control panel with separate Overview, Services,
  Domains and Connections views.
- Explicit direct-port mode: when `in_port` is set, EdgeBridge publishes only
  that TCP port through Rathole and does not create a Caddy/443 route. Caddy
  proxy mode is reserved for services that leave the public port empty.
- Domain removal, Cloudflare zone import, masked connection status and
  automatic Controller restart after connection settings are saved.

Remaining production gates before a public release:

- Encrypted-at-rest secret storage and optional mTLS as the recommended
  production hardening path (bearer auth/RBAC and the enrollment code exist).
- Explicit Proxmox guest port reachability checks.
- QEMU-specific production E2E validation; LXC E2E was exercised on CT101.
- Wildcard DNS-01 issuance is implemented with Cloudflare and periodic renewal;
  a live issuance still requires a configured `ACME_EMAIL` and a successful
  production CA challenge.
- Metrics, retry policy, and a broader QEMU/LXC regression matrix.
- Full production browser matrix and external-network validation for custom
  ports; direct custom ports must use DNS-only records because Cloudflare
  proxy does not carry arbitrary ports such as 8096.
