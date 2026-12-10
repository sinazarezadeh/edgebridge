# Cloudflare token requirements

Create a scoped API Token for the required Zone with:

- `Zone:Read` for the target zone
- `DNS:Edit` (DNS Write) for the target zone only

Do not use the global API key. Store the token only in `CLOUDFLARE_API_TOKEN` or an external secret store. EdgeBridge never returns it through the API and does not log it. The adapter uses DNS-only A records by default and deletes only records it can resolve for the requested hostname.
