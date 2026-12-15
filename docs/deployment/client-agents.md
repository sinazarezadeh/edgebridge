# EdgeBridge client agents

EdgeBridge uses one Controller protocol for all client platforms. The Agent
reports a platform-specific inventory, receives desired services, starts the
Rathole client for each desired route, and reports lifecycle state back to the
Controller.

## Supported client modes

- **Proxmox**: inventory is read through the local Proxmox REST API. The
  Proxmox panel plugin launches the Controller UI; the Agent remains the
  tunnel and inventory bridge.
- **Linux**: the Agent advertises the host as a selectable `linux/host` guest,
  runs under systemd, and manages Rathole routes for host services.
- **Windows**: the Agent advertises the host as a selectable `windows/host`
  guest and runs as the native `EdgeBridgeAgent` Windows service.

For Linux and Windows, the current client release manages EdgeBridge routes and
reports the local host and its discovered services as inventory. The Controller
can queue only `start`, `stop`, or `restart` for a service already present in
that Agent's inventory; arbitrary commands and third-party application
installation are not supported.

The lifecycle endpoint is:

```text
POST /api/v1/agents/{agent_id}/host-services/{service_name}/action
{"action":"restart"}
```

The Agent executes the action through `systemctl` on Linux or `sc.exe` on
Windows and reports `Active` or `Failed` with an error message. Pending and
reported actions are persisted by the Controller when PostgreSQL is enabled.

For a separate Linux smoke test on a Proxmox LXC, a root operator on the
Proxmox node can use `deploy/testing/linux-client-smoke.sh`. It borrows the
existing Agent environment without printing credentials, observes the CT
heartbeat/inventory through the Controller, and removes its temporary process
and files on exit.

## Linux installation

Run the installer as root with the Agent binary (or HTTPS URL), Controller
identity, and Rathole parameters:

```sh
sudo sh deploy/linux/install-agent.sh ./edgebridge-agent \
  https://edgebridge.example.com linux-01 linux-01 API_TOKEN \
  203.0.113.10:2333 RATHOLE_TOKEN NOISE_SERVER_PUBLIC_KEY ./rathole
```

The installer creates `/etc/edgebridge/agent.env`, installs the systemd unit,
and enables automatic restart.

To update an installed Linux Agent while keeping a rollback copy:

```sh
sudo sh deploy/linux/update-agent.sh ./edgebridge-agent SHA256_CHECKSUM
```

## Windows installation

Open an elevated PowerShell session and run:

```powershell
Set-ExecutionPolicy Bypass -Scope Process
.\deploy\windows\install-agent.ps1 `
  -Source .\edgebridge-agent.exe `
  -ControllerUrl https://edgebridge.example.com `
  -AgentId win-01 -NodeId win-01 -ApiToken API_TOKEN `
  -RatholeRemoteAddr 203.0.113.10:2333 `
  -RatholeToken RATHOLE_TOKEN -NoisePublicKey NOISE_SERVER_PUBLIC_KEY `
  -RatholeSource .\rathole.exe
```

The installer registers `EdgeBridgeAgent` as an automatic Windows service and
stores configuration in machine environment variables under the EdgeBridge
installation directory.
The service name defaults to `EdgeBridgeAgent`; set
`EDGE_WINDOWS_SERVICE_NAME` before registration when an isolated test service
name is required.

To update it from an elevated PowerShell session, with an optional SHA-256
check and automatic rollback if the service cannot restart:

```powershell
.\deploy\windows\update-agent.ps1 -Source .\edgebridge-agent.exe -Sha256 SHA256_CHECKSUM
```

## Security boundary

Enrollment tokens, API tokens, Rathole tokens, and private TLS keys are never
returned by inventory endpoints. Use a dedicated Agent identity per host and
rotate enrollment/API credentials when a host is decommissioned.
