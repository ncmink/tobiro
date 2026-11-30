# Biebie Kube MCP — Tobiro boundary (P2)

P2 adds Tobiro **Published Services** UI and Wails APIs only. It does **not**
change Biebie Kube or `biebie-protocol` (P3 handoff).

## Division of responsibility

| Concern | Owner |
|---------|--------|
| cloudflared process, connector token file, loopback reachability | Tobiro |
| MCP grants, bearer tokens, Kubernetes RBAC, safe exports | Biebie Kube |

Tobiro must **never** receive or store MCP grant tokens, kubeconfig, or cluster
credentials.

## Target example (future)

- Local origin (when Kube exposes Streamable HTTP MCP): `http://127.0.0.1:17890/mcp`
- User-owned public URL: `https://kube.example.com/mcp`
- Remote client (e.g. Grok) still configures the **MCP bearer** from a Kube grant

Cloudflare only provides **network transport**. HTTP 401 from an authenticated
origin means reachability, not successful MCP authorization.

## Future handoff (P3 — not implemented)

A protocol proposal may let Biebie Kube suggest:

- Service name
- Local origin URL
- Path
- Display metadata

User approval in Tobiro would still be required to create or start a publication.

## Testing

Integration tests use a disposable `httptest` HTTP server as origin and a compiled
fake `cloudflared` binary — no Biebie Kube dependency and no production
infrastructure. Requires `cloudflared` **2025.4.0+** when testing against a real
binary.