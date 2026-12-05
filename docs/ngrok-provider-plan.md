# ngrok provider implementation plan

**Prerequisite:** Approved [ngrok-provider-design.md](ngrok-provider-design.md) (NG-00).  
**Rule:** Do not combine slices into one unreviewed change. Each slice should be reviewable and testable on its own.

---

## Slice overview

| Slice | Goal | Touches production code? |
| --- | --- | --- |
| NG-00 | Audit + design docs | No (complete) |
| NG-01 | Provider contracts, domain schema, migration | Yes |
| NG-02 | ngrok SDK adapter + fakes | Yes |
| NG-03 | Authtoken credentials + Wails | Yes |
| NG-04 | Published Services UX + bindings | Yes |
| NG-05 | HTTP/MCP forwarding verification | Yes + tests |
| NG-06 | Lifecycle hardening, concurrency, shutdown | Yes |
| NG-07 | Release validation, docs, live ngrok | Yes + operator |

---

## NG-01 — Provider contracts and configuration

**Deliverables:**

- `domain.PublishProviderNgrok`, `NgrokSettings`, `ExposureScope`, validation split by provider.
- Provider registry interface in `internal/publish/`; refactor `Manager.Start/Stop/watch` to dispatch.
- Cloudflare path unchanged in behaviour; extract `cloudflareProvider` implementing interface.
- `schemaVer` 5 migration tests; legacy profiles load as `cloudflare`.
- Consent rules: ngrok skips `TunnelRoutesAcknowledgedAt`; requires exposure-scope acknowledgement.
- `sensitivePublicationChange` includes ngrok fields.

**Acceptance criteria:**

- All existing `internal/publish/*_test.go` and Cloudflare integration tests pass unchanged.
- Unknown `provider` rejected at validate.
- ngrok profile validates without `tunnelId` / `publicHostname` when `domainMode=assigned`.
- `whole_origin` requires explicit consent string in UI contract (wired in NG-04).

**Out of scope:** SDK dependency, UI.

---

## NG-02 — Native ngrok SDK provider

**Deliverables:**

- `go get golang.ngrok.com/ngrok/v2@v2.6.0` (pin in `go.mod`; record transitive modules in progress ledger).
- Package `internal/publish/ngrok/`:
  - `provider.go` — connect, forward/listen, stop, disconnect.
  - `scoped_proxy.go` — path-only exposure handler (NG-01 scope enum).
  - `fake/` — deterministic fake agent for unit tests (no network).
- Wire into registry; `ownedSession` with generation + cancel.
- Map SDK errors to typed failures: auth, quota, domain conflict, unsupported URL.
- Client info: `ngrok.WithClientInfo("tobiro", appVersion)`.

**Acceptance criteria:**

- Fake tests: successful start returns HTTPS URL; stop clears handle; cancel during start leaves no ghost runtime.
- Stale generation: late callback does not update runtime.
- No `NGROK_AUTHTOKEN` env mutation; token from secrets only.
- Binary size delta recorded in progress ledger (before/after `go build`).

**Out of scope:** Wails account APIs, full UI.

---

## NG-03 — Secure credentials

**Deliverables:**

- `NgrokSecrets` parallel to `TunnelSecrets` (or generalized `PublicationSecrets`).
- Wails: `SetNgrokAuthtoken`, `HasNgrokAuthtoken`, `DeleteNgrokAuthtoken` on `App`.
- Start failure when store is memory fallback and provider is ngrok.
- Block credential delete/replace when any ngrok publication active.
- Tests: redaction, unavailable store, rotation during run rejected.

**Acceptance criteria:**

- Grep/bindings: no method returns authtoken string.
- `govulncheck` / `go test ./internal/publish/...` pass.

---

## NG-04 — Published Services UX

**Deliverables:**

- Provider choice step in wizard; ngrok branch (steps 1–4 per design).
- Settings area: ngrok account card (masked input, status only).
- Remove global `cloudflared.supported` gate for ngrok Start.
- Detail/diagnostics: provider-specific rows; copy URL uses **confirmed** runtime URL.
- Regenerate Wails bindings; update `publishedStatus.ts` for new error presentations.
- Screenshots for design review (progress ledger).

**Acceptance criteria:**

- `npm run build` passes.
- Cloudflare wizard regression manually smoke-tested.
- ngrok Save without publish does not call `Start`.

---

## NG-05 — Connectivity and MCP verification

**Deliverables:**

- Path isolation integration tests (local test server).
- Header preservation tests (Authorization, `Mcp-Session-Id` if applicable).
- SSE/streaming smoke with `httptest` + long response.
- Public verify: optional SSRF-safe dial for ngrok hostnames.
- Document interstitial behaviour for browser vs MCP client.

**Acceptance criteria:**

- Tests run without live ngrok account in CI.
- MCP scenarios documented with commands in progress ledger for NG-07 live run.

---

## NG-06 — Lifecycle hardening

**Deliverables:**

- Concurrent Start/Stop/Delete; multiple ngrok + Cloudflare publications.
- App shutdown drains ngrok endpoints.
- Network drop simulation via fake disconnect events.
- Credential removal mid-flight.
- Windows + Linux compile (`GOOS=windows`, `GOOS=linux`) for publish packages.

**Acceptance criteria:**

- `go test -race ./internal/publish/...` pass.
- No goroutine leak in repeated start/stop test (optional `testing.AllocsPerRun` / timeout guard).

---

## NG-07 — Release validation

**Deliverables:**

- Update [published-services.md](published-services.md) feature section (shipped, not proposal).
- Operator live checklist with disposable authtoken (secure entry, not in repo).
- Evidence table in [ngrok-provider-progress.md](ngrok-provider-progress.md).
- Distribution/terms clearance recorded.

**Acceptance criteria:**

| Gate | Command / action |
| --- | --- |
| Go tests | `go test -count=1 ./...` |
| Race | `go test -race ./internal/publish/...` |
| Vet | `go vet ./...` |
| Vuln | `govulncheck ./...` |
| Frontend | `cd frontend && npm test && npm run build` |
| Bindings | `wails3 generate bindings -ts` |
| Cross-build | `GOOS=windows GOARCH=amd64 go build .` (and linux) |
| Hygiene | `git diff --check` |
| Live ngrok | Operator sign-off + MCP client run |
| Native desktop | Tobiro smoke: create ngrok publish, copy URL, stop, quit |

Statuses must be one of: **passed**, **failed**, **not executed**, **blocked** (with reason).

---

## Test matrix (required coverage)

| Category | Cases |
| --- | --- |
| Compatibility | Existing Cloudflare profiles load; schema 4→5 migration |
| Credentials | Missing, invalid, revoked; store unavailable; replace/remove blocked when active; no leakage in logs/bindings |
| Domain | Assigned mode success; explicit URL; conflict; quota; unsupported custom domain |
| Lifecycle | Start ok/fail; cancel start; stop/restart; shutdown; auto-reconnect on/off; concurrent profiles |
| Health | Origin down; public 401 vs 404; stale runtime after stop |
| Exposure | Path-only blocks `/admin`; whole-origin allows |
| MCP/HTTP | Streamable HTTP init; tools/list; SSE; cancel; headers preserved |
| Security | No env token; no SSRF from probe; consent required |

Use fakes for unit/CI; tagged `integration` + `ngrok_live` for operator-only tests.

---

## Dependency and licensing checklist (NG-02)

- [ ] Pin `golang.ngrok.com/ngrok/v2 v2.6.0`
- [ ] Record `go mod why -m` transitive list
- [ ] Confirm MIT license file in module
- [ ] Confirm ngrok ToS distribution clarification (NG-07 gate)

---

## Stop conditions

- NG-00 ends at documentation + design approval — **no production code**.
- Do not enable ngrok in production builds until NG-03 (credentials) and consent paths are complete.
- Do not claim MCP compatibility in release notes until NG-07 live MCP row is **passed**.