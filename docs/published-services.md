# Published Services (P2)

Tobiro can expose loopback HTTP services through **Cloudflare Named Tunnel**
(cloudflared) or **ngrok BYOA** (embedded Go agent SDK). This is **generic service
publishing** — not part of `VPNProfile`.

> **ngrok:** Assigned-domain mode, path-only exposure default, shared authtoken in the
> OS store (`tobiro/ngrok/authtoken`). Design and rollout evidence:
> [ngrok-provider-design.md](ngrok-provider-design.md),
> [ngrok-provider-plan.md](ngrok-provider-plan.md),
> [ngrok-provider-progress.md](ngrok-provider-progress.md). Live MCP / ToS sign-off rows
> may still be open in the progress ledger.

## What Tobiro owns

- Detecting and running the official `cloudflared` binary
- Storing the connector **token** in the OS credential store (Keychain, Credential
  Manager, or Secret Service)
- Writing a permissioned **runtime token file** for `--token-file` only (Unix `0600`;
  Windows ACL best-effort) — tokens never appear in argv, `data.json`, UI, or activity logs
- Process lifecycle: start, stop, restart, bounded reconnect, shutdown cleanup
- Separate health dimensions: process, tunnel metrics, loopback origin, optional
  public HTTPS probe

## What Tobiro does not own

- Cloudflare account, DNS, dashboard ingress routes, or API tokens
- Application authorization (e.g. Biebie Kube MCP bearer grants)
- Biebie Kube or `biebie-protocol` (unchanged in P1)

## Persistence

- `data.json` schema version **4** adds `publishedServices[]`
- Older files load unchanged; runtime always starts **disconnected**
- Tunnel tokens live at `SecretRef` = `tobiro/<serviceId>/tunnel`

## Security defaults (P1)

- Loopback origins only (`127.0.0.1` / `localhost`)
- No automatic publication or auto-start on profile create
- Start requires stored token **and** recorded publication + tunnel-route acknowledgement
- One dedicated Cloudflare tunnel id per publication profile (MVP)

## Runtime token files

Default directory: `~/Library/Caches/tobiro/tunnel-tokens/` (macOS). Override for
tests or custom layouts with `TOBIRO_TUNNEL_TOKEN_DIR`. Stale files are removed on
startup recovery.

## Desktop UI (P2)

- Workspace route **Published Services** (separate from VPN / SSH connections)
- Compact service list with human-readable status derived from process, tunnel,
  origin, and public observations (never “healthy” from tunnel alone)
- Add-service wizard (presets + remotely managed tunnel + guided setup script;
  local credentials-file import is explicitly unsupported)
- Edit dialog, consent modal, contextual primary actions, detail drawer with
  connection path / configuration / activity / diagnostics
- Requires **cloudflared 2025.4.0+** for connector token files
- Public hostnames are stored exactly as entered (no silent rename)
- **cloudflared config path:** optional `tunnelConfigPath` per service (absolute or `~/…`, `.yml`/`.yaml`).
  Empty = auto-detect `~/.cloudflared/tobiro-<name|tunnel-uuid>.yaml`. Changing it is security-sensitive
  (consent resets). The effective path is shown as `effectiveConfigPath`.
- **Validate ingress button** (wizard, Edit, Diagnostics) runs
  `cloudflared tunnel --config <file> ingress validate` and `ingress rule <public URL>` inside Tobiro
  (`ValidatePublishedIngress`, 20s timeout). A rule match on `http_status:404` is flagged as unreachable.

## P3+ (not in scope yet)

Biebie Kube handoff and Streamable HTTP MCP over published endpoints. Biebie Kube
remains the authorization boundary for Kubernetes MCP.