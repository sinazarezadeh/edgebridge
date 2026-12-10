# Cloudflare token requirements

## Single-zone mode

Create a scoped API Token for the required Zone with:

- `Zone:Read` for the target zone
- `DNS:Edit` (DNS Write) for the target zone only

Do not use the global API key. Store the token only in
`CLOUDFLARE_API_TOKEN` or an external secret store. EdgeBridge never returns
it through the API and does not log it.

## All zones in one account

To enumerate and manage multiple domains from the Connections page, enter the
Cloudflare Account ID and use a token whose zone resource is **All zones** with
`Zone:Read` and `DNS:Edit` (DNS Write). A token restricted to one Zone ID can
only see that zone; the API cannot expand its permissions. In account mode,
EdgeBridge resolves the correct Zone ID from each hostname before creating or
deleting a record.

The adapter uses DNS-only A records by default and deletes only records it can
resolve for the requested hostname.
