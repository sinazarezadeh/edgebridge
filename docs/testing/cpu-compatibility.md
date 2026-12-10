# Legacy CPU compatibility matrix

The MVP build baseline is `GOAMD64=v1`; it must run without AVX, AVX2 or SSE4 requirements.

| Component | Build target | Required test |
|---|---|---|
| Controller | Linux amd64, `GOAMD64=v1` | `go test ./...` and startup on oldest VPS |
| Agent | Linux amd64, `GOAMD64=v1` | heartbeat, enrollment, reboot recovery |
| Rathole | Rust target matching the oldest Node | tunnel start, reconnect and sustained TCP transfer |

Before release, run the binaries on the oldest real Proxmox Node. A green build on a modern CI runner is not evidence of compatibility with the deployment fleet.

## Verified node

The deployed test node is an Intel Atom D525 at 1.80 GHz. The Agent is an
`x86-64` static ELF and is running with `GOAMD64=v1` compatibility; Rathole is
also an `x86-64` static ELF. The Agent and two Rathole client processes were
running successfully on this node while heartbeat, inventory and the direct
TCP service were active. The observed Agent memory was approximately 8.6 MiB
(`MemoryCurrent`); this is an operational observation, not a universal upper
bound.
