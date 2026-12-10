# Agent installation

1. Copy the `edgebridge-agent` binary to `/usr/local/bin/edgebridge-agent`.
2. Copy `edgebridge-agent.service` to `/etc/systemd/system/`.
3. Create `/etc/edgebridge/agent.env` with `EDGE_CONTROLLER_URL`, `EDGE_API_TOKEN`, `EDGE_AGENT_ID`, and `EDGE_NODE_ID`.
4. Run `systemctl daemon-reload && systemctl enable --now edgebridge-agent`.

The unit restarts the agent after crashes and waits for network availability after a node reboot. Production deployments should replace the shared API token with the mTLS enrollment flow.
