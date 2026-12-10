# ADR-006: Rathole is an independent subsystem

Status: Accepted

Rathole configuration and process lifecycle are isolated behind the TunnelProvider boundary. Service lifecycle code only requests `Ensure` and `Remove`; it does not construct Rathole protocol details. The adapter owns client/server configuration, process startup, reload and stop behavior.

This boundary allows Rathole to be replaced or upgraded without changing Service Manager semantics.
