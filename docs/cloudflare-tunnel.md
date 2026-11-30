# Cloudflare Named Tunnel (remotely managed)

## User setup (outside Tobiro)

1. Create a **Named Tunnel** in Cloudflare Zero Trust / dashboard.
2. **Setup script** (`scripts/publish/create-tunnel.sh`) writes `~/.cloudflared/tobiro-<name>.yaml`
   with DNS (`tunnel route dns`), hostname, path (e.g. `/mcp`), and service
   `http://127.0.0.1:17890/mcp`, then validates ingress. Tobiro passes `--config` to that
   file when starting cloudflared (so your global `config.yml` is not mixed in).
3. **Manual alternative:** dashboard **Routes** → published hostname + path + service URL.
4. Remote clients (e.g. Grok) use `https://<hostname><path>` — MCP authorization stays on the origin app
   (e.g. Biebie Kube bearer), not on the tunnel.
5. Copy the **connector token** for this tunnel (not account-wide API keys).

An imported tunnel may expose **additional routes** beyond what you record in Tobiro. You must acknowledge that risk in the app before start, and again after security-sensitive profile changes.

## Setup script (optional)

The **Add service** dialog has a **No tunnel yet? Create one with a script** panel
(new services only). It offers `scripts/publish/create-tunnel.sh` (macOS / Linux)
or `create-tunnel.ps1` (Windows), defaulting to the current device, prefilled with
the dialog values. **Copy for terminal** writes the script to a temp file and runs
it; **Save script…** saves a copy.

The script:

1. Detects OS and CPU architecture.
2. Installs or upgrades `cloudflared` to 2025.4.0+ (Homebrew / winget, else the
   official GitHub release into `~/.local/bin` or `%LOCALAPPDATA%\Programs\cloudflared`).
3. Runs `cloudflared tunnel login` if no origin certificate exists.
4. Reuses or creates the named tunnel, then `cloudflared tunnel route dns`
   (pass `--overwrite-dns` / `-OverwriteDns` to replace an existing record).
5. Prints the form values and copies the connector token to the clipboard.

Re-check ingress any time you edit the YAML:

```bash
cloudflared tunnel --config ~/.cloudflared/tobiro-<name>.yaml ingress validate
```

You should see `Validating rules from …` and `OK` (some builds also accept `ingressvalidate` as one word).
Optional: `cloudflared tunnel --config <file> ingress rule "https://<hostname><path>"` to see which rule matches.

Tunnels created this way are **locally managed** (no dashboard ingress), so Tobiro
passes `--url <local origin>` to `cloudflared`. Dashboard-managed tunnels replace
that with their remote ingress. A `~/.cloudflared/config.yml` with `ingress:`
rules is still read by `cloudflared` by default and can conflict with `--url`.

## Tobiro setup (P2 UI)

1. Open **Published Services** in the Tobiro workspace.
2. **Add service** — name, tunnel UUID, connector token, loopback origin, public hostname/path.
3. **Acknowledge publication risks** (consent is bound to the current profile revision).
4. **Start** — Tobiro runs the owned `cloudflared` child only.

## cloudflared invocation

Tobiro runs (argv only, no shell):

```text
cloudflared tunnel --no-autoupdate \
  --metrics <loopback-host:port> \
  run --token-file <permissioned-runtime-file> \
  --url <loopback-origin> \
  <tunnel-uuid>
```

Requirements:

- `cloudflared` **2025.4.0** or newer (for remotely-managed `--token-file`; see [run parameters](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/configure-tunnels/cloudflared-parameters/run-parameters/))
- Binary detected on `PATH` or common install paths, or `CloudflaredPath` override on the profile

Tokens are **never** passed on the command line — only through a permissioned runtime file.

## Runtime token files

- Created with exclusive open (`O_EXCL`) under a secure runtime directory (default cache location per OS).
- Override directory with `TOBIRO_TUNNEL_TOKEN_DIR` for tests or custom layouts.
- Unix: mode `0600`; Windows: best-effort restrictive ACL plus read-only attribute (not equivalent to Unix permissions).
- Removed on connector shutdown; crash recovery avoids deleting files owned by another active instance.

## Health

| Dimension | Source |
|-----------|--------|
| Process | Owned child `exec.Cmd` lifecycle |
| Tunnel | Loopback metrics HTTP — not inferred from process alone |
| Origin | Bounded HTTP GET to configured loopback origin (401/403 may still mean reachable; not MCP auth) |
| Public | Optional explicit HTTPS GET — does **not** verify dashboard routes or send tokens |

Probes: bounded timeouts and body size, loopback-only origins, redirects disabled.

## Limitations

- Remotely managed token mode only (no local YAML import, OAuth, API tunnel create)
- No automatic `cloudflared` install
- Does not kill unrelated `cloudflared` processes
- Stopping Tobiro does not guarantee the public hostname is down if other replicas run
- Public reachability is not proof of MCP or application authorization