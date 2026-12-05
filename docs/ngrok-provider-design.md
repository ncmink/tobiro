# ngrok provider design (NG-00)

**Status:** Design review — not implemented in production code.  
**Date:** 2026-12-05  
**Scope:** Bring Your Own Account (BYOA) ngrok via embedded Go Agent SDK for Tobiro Published Services.

Tobiro connects. Applications authenticate. Users stay in control.

---

## 1. Objective

Add a second publication provider alongside existing Cloudflare Named Tunnel support so users **without a domain** can expose a local HTTP service over HTTPS with:

1. Free ngrok account + Authtoken (operator-owned).
2. Minimal setup in Tobiro (no ngrok CLI install, no separate ngrok process).
3. Copy-paste public URL for webhooks, MCP clients, and other tools.

Non-goals for this design: shared Tobiro ngrok account, relay server, MCP auth engine, background system daemon, TCP/TLS tunnel modes, OAuth with ngrok, automatic paid upgrades.

---

## 2. Repository audit (2026-12-05)

### 2.1 Backend

| Area | Path | Finding |
| --- | --- | --- |
| Publication manager | `internal/publish/manager.go` | Owns `owned` map (cloudflared `*exec.Cmd`), `runtimeState`, health loops, bounded reconnect (`maxReconnectAttempts`), `Shutdown()`. **No provider registry** — Cloudflare is implicit everywhere. |
| Cloudflare adapter | `internal/publish/cloudflare/` | Detect, run, token file, metrics readiness, ingress validation, log observation. |
| Profiles | `internal/publish/profiles.go`, `internal/domain/published_service.go` | Single provider constant `cloudflare`; `Validate()` requires tunnel ID + public hostname; per-profile `SecretRef` → tunnel token; `ensureUniqueTunnel` per Cloudflare tunnel UUID. |
| Secrets | `internal/publish/secrets.go` | `TunnelSecrets` → OS store via `security.SecureCredentialStore`; `GetTunnelToken` for start only. |
| Health | `internal/publish/health.go`, `probehttp.go` | Separate dimensions: process, tunnel (metrics/logs), origin (loopback GET), public (HTTPS GET, no auth). SSRF: loopback-only origin probes; redirects blocked. |
| Persistence | `internal/store/store.go` | `schemaVer = 4`, `publishedServices[]` metadata only. |
| Wails | `service_published.go` | Cloudflare-centric views (`HasTunnelToken`, `ValidatePublishedIngress`, `fetchTunnelTokenIfNeeded` on create). |
| App wiring | `main.go` | `publish.NewManager`; `resolveSecretStore()` **falls back to in-memory** store if Keychain unavailable. |

### 2.2 Frontend

| Area | Path | Finding |
| --- | --- | --- |
| Workspace | `frontend/src/views/PublishedServices.vue` | List, wizard, consent; **Start gated on `cloudflared.supported`**. |
| Wizard | `frontend/src/components/PublishedServiceWizard.vue` | Cloudflare tunnel UUID, token paste/auto-fetch, public hostname/path. |
| Status | `frontend/src/lib/publishedStatus.ts` | Presentation derived from process/tunnel/origin/public; never equates tunnel connected with publicly reachable. |
| Store | `frontend/src/stores/published.ts` | `DetectCloudflared`, polling, CRUD via Wails. |

### 2.3 Gaps for ngrok

- No `Provider` interface or registry dispatch from `Manager.Start` / `Stop` / `watchProcess`.
- Profile model has no ngrok domain mode, exposure scope, or account credential ref separate from per-tunnel token.
- Start consent always requires `TunnelRoutesAcknowledgedAt` (Cloudflare-specific).
- Public URL is computed from stored hostname before connector confirms edge URL (ngrok assigned domain must be **runtime-only until SDK returns**).
- UI assumes connector token + cloudflared for every publication.

---

## 3. Official SDK and service evidence

Pinned candidate for implementation (verify again at NG-02 pin time):

| Item | Value |
| --- | --- |
| Module | `golang.ngrok.com/ngrok/v2` |
| Tag | [v2.6.0](https://github.com/ngrok/ngrok-go/tree/v2.6.0) (2025-11-16) |
| License (source) | MIT (`LICENSE.txt` in repo) |
| Go minimum (ngrok-go) | 1.25.7 (`go.mod`) |
| Tobiro Go | 1.26.0 (`go.mod`) |

**API surface (v2.6.0, from tagged source):**

- `ngrok.NewAgent(ngrok.WithAuthtoken(token), …)` — pass token in code; **do not** rely on `os.Getenv` / global `DefaultAgent`.
- `Agent.Connect(ctx)`, `Agent.Disconnect()`.
- `Agent.Forward(ctx, upstream, opts…)` or `Listen` + manual forward; `Endpoint.URL()` for discovered HTTPS URL.
- `Endpoint.Done()` / wait for lifecycle; events include `EventAgentDisconnected`, `EventHTTPRequestComplete` (metadata only — do not log bodies).

**Plan behaviour (from ngrok docs, re-verify before ship):**

- [Free plan](https://ngrok.com/docs/pricing-limits/free-plan-limits): one **assigned development domain** per account; up to 3 online endpoints; omit `WithURL` to use assigned domain on `ngrok http`-style flows.
- Do **not** promise random ephemeral URLs on Free; do **not** fabricate public URL in UI before SDK confirms.
- [Explicit URL mode](https://ngrok.com/docs/getting-started/go): `ngrok.WithURL` for reserved/custom endpoints where account permits.
- Free tier may show [browser interstitial](https://ngrok.com/docs/pricing-limits/free-plan-limits) on some HTML GETs; non-browser clients (curl, MCP) often unaffected — document for operators.

**Documentation links:**

- [Agent SDKs](https://ngrok.com/docs/agent-sdks)
- [Go quickstart](https://ngrok.com/docs/getting-started/go)
- [Authtoken](https://dashboard.ngrok.com/get-started/your-authtoken)
- [Pricing & limits](https://ngrok.com/pricing)

### 3.1 Distribution and terms (unresolved — gate before public release)

- SDK **source** is MIT.
- [ngrok Terms of Service](https://ngrok.com/tos) § Use of Services grants limited rights to use Services and, separately, to distribute the **ngrok Agent** to Customer Licensees only under specific conditions; distribution to customers with **their own accounts** may require **prior written consent**.
- **Action before NG-07 release:** Obtain written clarification whether embedding `ngrok-go` in Tobiro BYOA builds constitutes “distribution of the ngrok Agent” under current terms. Document answer in `ngrok-provider-progress.md`. Do not treat MIT as permission to operate hosted integration without compliance review.

---

## 4. Architecture

```mermaid
flowchart TB
  subgraph ui [Published Services UI]
    Wizard[Wizard / Detail]
    Store[Pinia published store]
  end
  subgraph wails [Wails App]
    SP[service_published.go]
  end
  subgraph pub [internal/publish]
    Mgr[Manager]
    Reg[Provider registry]
    CF[CloudflareProvider]
    NG[NgrokProvider]
    Health[health + probes]
  end
  subgraph cred [OS credential store]
    KS[Keychain / Credential Manager / Secret Service]
  end
  Wizard --> Store --> SP --> Mgr
  Mgr --> Reg
  Reg --> CF
  Reg --> NG
  Mgr --> Health
  CF --> cloudflared[cloudflared process]
  NG --> sdk[ngrok-go Agent]
  NG --> KS
  CF --> KS
```

### 4.1 Provider contract (proposed)

```go
// Conceptual — names TBD in NG-01
type ConnectorProvider interface {
    Provider() domain.PublishProvider
    Start(ctx context.Context, profile domain.PublishedServiceProfile, secrets ProviderSecrets) (ConnectorHandle, error)
}

type ConnectorHandle interface {
    Stop(ctx context.Context) error
    // Observations for health layer (no secrets)
    ConnectorState() domain.TunnelConnectivity
    ConfirmedPublicBaseURL() string // empty until known
    LogSink() io.Reader // optional, redacted
}
```

- **Manager** keeps: profile CRUD delegation, consent checks, generation/intent, health ticker, reconnect policy composition, `owned` map keyed by service ID.
- **Cloudflare:** existing `ownedProcess` with PID, metrics, token file cleanup.
- **ngrok:** `ownedSession` (no PID): agent + endpoint handles, cancel func, generation counter.
- First ngrok slice: **one agent + one endpoint per active publication** (no shared session pool) to avoid cross-publication Stop/credential races; accept higher agent-slot usage on Free (3 concurrent agents).

### 4.2 Reconnect ownership

- **Cloudflare:** Tobiro `scheduleReconnect` after process exit (existing).
- **ngrok:** Rely on SDK session behaviour where applicable; Tobiro **must not** stack an unbounded second retry loop on top. Manager may:
  - honour `AutoReconnect` by re-invoking `Start` with bounded attempts and generation guard, **or**
  - map disconnect to `failed` when `AutoReconnect` is false.
- Stale completions: any async callback checks `generation` / `serviceID` before mutating runtime.

### 4.3 Shutdown

- `Manager.Shutdown()` (already called from app lifecycle) must call each owned ngrok handle `Stop` and `Agent.Disconnect` as needed.
- No new background daemon; quitting Tobiro tears down owned endpoints.

---

## 5. Profile and schema (proposed)

Extend `PublishedServiceProfile` / `PublishedServiceInput` without breaking Cloudflare wire JSON:

| Field | Cloudflare | ngrok |
| --- | --- | --- |
| `provider` | `cloudflare` | `ngrok` |
| `tunnelId`, `authMode`, `cloudflaredPath`, `tunnelConfigPath`, `metricsListen` | required / used | ignored (may remain empty in store) |
| `publicHostname`, `publicPath` | user-entered edge host | `publicPath` still user path suffix; hostname **optional** in assigned mode |
| `secretRef` | per-service tunnel token | **ngrok:** separate global account ref (see below) OR per-publication ref — **design choice NG-01:** single account credential `tobiro/ngrok/account` reused by all ngrok profiles |
| New: `ngrokDomainMode` | — | `assigned` \| `explicit` |
| New: `ngrokEndpointURL` | — | set only when `explicit` (validated HTTPS base, no path) |
| New: `exposureScope` | — | `path_only` (default MCP/webhook) \| `whole_origin` (explicit web apps) |
| `originHost`, `originPort`, `originPath` | loopback | same validation |
| Consent | publication + **tunnel routes** ack | publication ack + exposure scope ack (no dashboard ingress ack) |

**Migration:** bump `schemaVer` to 5 in NG-01; existing rows default `provider: cloudflare`; load unchanged.

**Sensitive changes** (increment `configRevision`, clear consent): origin, public path, exposure scope, domain mode, explicit URL, provider switch, ngrok account credential replacement.

**Runtime-only fields** (never in `data.json`):

- `confirmedPublicURL` (full HTTPS URL including path exactly once for copy/verify)
- `providerAuthState` (credential saved ≠ authenticated ≠ endpoint online)
- `detail` / `error` redacted strings

---

## 6. Credential lifecycle (ngrok Authtoken)

| Rule | Implementation intent |
| --- | --- |
| Storage | Reuse `security.SecureCredentialStore` + `logging.Protect()` |
| Reference | Fixed ref e.g. `tobiro/ngrok/authtoken` (not user-chosen paths) |
| Wails | `SetNgrokAuthtoken`, `HasNgrokAuthtoken`, `DeleteNgrokAuthtoken` — **no Get** binding |
| SDK | Pass token only via `ngrok.WithAuthtoken(token)` at connect time |
| Fail closed | If OS store unavailable, **reject** ngrok publish/start (stricter than VPN credential fallback) |
| Rotation | Block replace/delete while any ngrok publication is starting/running/reconnecting |
| Profile delete | Does not delete shared account token or ngrok-side domain |
| Logs/diagnostics | Never print token; SDK logger wrapped/redacted |

Dashboard link in UI: [Get Authtoken](https://dashboard.ngrok.com/get-started/your-authtoken).

---

## 7. Exposure boundary (user decision: path-limited default)

**Problem:** `Agent.Forward` to `http://127.0.0.1:PORT` exposes **all paths** on that origin; appending `/mcp` to the public URL alone does not restrict reachability.

**Design:**

| `exposureScope` | Behaviour |
| --- | --- |
| `path_only` (default) | Tobiro terminates HTTPS on ngrok edge, runs a **local scoped reverse proxy** (or path filter) that only forwards requests matching normalized `originPath` (e.g. `/mcp`); other paths return 404 at Tobiro edge handler without hitting upstream. |
| `whole_origin` | Forward entire origin; consent text states full port/path tree is public; recommended for “Web Application” preset only. |

**Forwarding requirements:**

- Preserve method, query, request body stream, Authorization, MCP session headers, `Content-Type`, SSE chunking, cancellation (`ctx`).
- Do not choose upstream URL from inbound `Host` / `X-Forwarded-*` without validation.
- No request/response body capture for diagnostics (metadata status/latency only where SDK events allow).
- No MCP protocol parsing or auth bypass.

**Tests (NG-05):** `/mcp` succeeds; `/admin`, `/mcp/../admin`, encoded variants rejected at edge handler.

---

## 8. Health and user-visible status

Keep four observation axes from `PublicationRuntime`:

1. **Process / connector** — running starting stopping failed (ngrok: no PID; “connector” = SDK session + endpoint)
2. **Tunnel / provider connectivity** — ngrok session connected / reconnecting / auth failed
3. **Origin** — loopback probe (`observeOrigin`)
4. **Public** — explicit verify (`VerifyPublicEndpoint`); 401/405 may mean reachable but app auth not verified

Extend `publishedStatus.ts` presentation labels per product spec (Authenticating, Domain unavailable, Account limit reached, etc.) driven by **runtime error kinds**, not by guessing.

**Never:**

- “Connected” because token is saved.
- “Reachable” because SDK connected without public HTTP check.
- Treat public HTTP 401 as successful application login.

**ngrok-specific diagnostics (collapsed):** plan name warnings from session banner, interstitial note for browser testers, link to ngrok Traffic Inspector docs (traffic may be visible in ngrok dashboard per their policy).

---

## 9. UX (high level)

**Add service — choose path:**

1. **ngrok** — “No domain required” → assigned dev domain when online.
2. **Cloudflare** — existing “Your domain + Named Tunnel” flow unchanged.

**ngrok wizard steps:**

1. Local service (name, preset, port, path, test local).
2. ngrok account (links to sign up + authtoken; save once).
3. Public endpoint (default assigned domain; advanced explicit URL).
4. Publish (consent + Save without publish vs Publish).

Hide: tunnel UUID, connector token, DNS, cloudflared config path.

**Provider-specific Start gates:**

- Cloudflare: `cloudflared` detected + tunnel token + route ack.
- ngrok: OS secure store + authtoken + consent (no cloudflared).

---

## 10. MCP and compatibility

Target pattern: local `http://127.0.0.1:8788/mcp` → public `https://<assigned-domain>/mcp` with path-only scope.

Upstream apps (Travosis, Biebie Kube MCP, etc.) must configure **allowed hosts** for the ngrok-assigned hostname; Tobiro documents example env vars only.

Verification (NG-05 / NG-07): Streamable HTTP, SSE, `tools/list`, `tools/call`, cancellation — with real MCP client, not browser GET alone.

---

## 11. Security and privacy summary

- Explicit publication consent; re-consent on sensitive edits.
- Loopback-only origins (`validateLoopbackOrigin`).
- HTTPS public endpoints via ngrok (TLS terminated at ngrok edge).
- No plaintext Authtoken in profile JSON, UI, logs, or argv.
- No automatic port scan; user supplies port.
- No Tobiro-hosted shared credentials.
- Deleting Tobiro profile does not delete ngrok account resources.

---

## 12. Open questions for design approval

1. **Written ngrok distribution consent** — legal/compliance sign-off (§3.1).
2. **Single vs per-profile Authtoken** — propose one account token for all ngrok profiles (simpler UX).
3. **Assigned URL display** — show “pending until first successful start” vs empty copy button.
4. **Public probe SSRF** — enforce resolved IP is public/CDN before GET (extend `publicProbeClient` dial hook).
5. **Windows store requirement** — hard-fail ngrok on memory fallback vs macOS/Linux only.

---

## 13. Acceptance for NG-00 (this document)

- [x] Repository audit with file references
- [x] Architecture and provider contract sketched
- [x] SDK version and API evidence cited
- [x] BYOA credential and exposure-scope design
- [x] Distribution/terms risk recorded
- [ ] **Design approval** from product/engineering before NG-01 code

**Next slice:** [ngrok-provider-plan.md](ngrok-provider-plan.md)