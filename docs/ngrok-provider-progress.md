# ngrok provider progress ledger

Living document for NG-00 through NG-07. Update after each slice merges.

---

## Current phase

| Phase | Status | Notes |
| --- | --- | --- |
| NG-00 Design | **Complete** | Docs |
| NG-01 | **Complete** | Domain schema v5, manager dispatch |
| NG-02 | **Complete** | `golang.ngrok.com/ngrok/v2@v2.6.0`, scoped proxy, fake agent |
| NG-03 | **Complete** | `SetNgrokAuthtoken` / OS store gate |
| NG-04 | **Complete** | Wizard provider choice, consent, status |
| NG-05 | **Partial** | Path isolation unit tests (no live MCP) |
| NG-06 | **Partial** | Shutdown + fake lifecycle tests |
| NG-07 | **Partial** | `go test ./internal/publish/...`, `npm run build` — live ngrok / ToS **open** |

---

## Design approval

| Item | Status | Date | Approver |
| --- | --- | --- | --- |
| [ngrok-provider-design.md](ngrok-provider-design.md) reviewed | Pending | — | — |
| Exposure scope (`path_only` default) | Approved by user (2026-12-05 conversation) | 2026-12-05 | Product |
| ngrok ToS distribution clarification | **Open** | — | Legal / ngrok |

---

## Evidence log

Record **passed** only with command output or artifact reference. Do not pre-fill future slices as passed.

### Automated tests

| Check | Slice | Status | Evidence |
| --- | --- | --- | --- |
| `go test ./internal/publish/...` | NG-01+ | **passed** | 2026-12-05 agent session |
| `npm run build` | NG-07 | **passed** | 2026-12-05 |
| `go test -race ./internal/publish/...` | NG-06 | Not executed | — |
| `go test ./...` | NG-07 | Not executed | — |
| `govulncheck ./...` | NG-07 | Not executed | — |
| Frontend unit tests | NG-07 | Not executed | — |
| `npm run build` | NG-07 | Not executed | — |
| `wails3 generate bindings -ts` | NG-04/07 | Not executed | — |
| `git diff --check` | NG-00 | Pending | Run after doc commit |

### Build / size

| Metric | Baseline (pre-ngrok) | After NG-02 | Status |
| --- | --- | --- | --- |
| macOS universal binary size | — | — | Not measured |
| `go.mod` direct deps count | — | — | Not measured |

### Cross-compilation

| Target | Status | Evidence |
| --- | --- | --- |
| `GOOS=windows GOARCH=amd64` | Not executed | — |
| `GOOS=linux GOARCH=amd64` | Not executed | — |

### Native desktop smoke

| Scenario | Status | Evidence |
| --- | --- | --- |
| Cloudflare regression | Not executed | — |
| ngrok wizard + publish | Not executed | — |
| Quit app stops ngrok endpoint | Not executed | — |

### Live ngrok (operator only)

**Requires:** Disposable authtoken via secure UI entry; explicit publication consent; no token in logs/repo/chat exports.

| Scenario | Status | Evidence |
| --- | --- | --- |
| Assigned dev domain URL returned | Not executed | — |
| Copy URL + external curl | Not executed | — |
| MCP initialize + tools/list | Not executed | — |
| Free plan interstitial (browser) documented | Not executed | — |

---

## SDK pin record

| Field | Value |
| --- | --- |
| Module | `golang.ngrok.com/ngrok/v2` |
| Intended tag | v2.6.0 |
| Added to `go.mod` | No (NG-02) |
| Go version check | Tobiro 1.26.0 ≥ ngrok-go 1.25.7 |

---

## Open risks

1. **Distribution / ToS** — embedding SDK vs distributing Agent; needs written answer before wide release.
2. **Memory credential fallback** — `main.go` today allows in-memory secrets; ngrok must fail closed.
3. **Path-only exposure** — requires Tobiro-side handler, not raw port forward alone.
4. **Public URL timing** — UI must not show fabricated hostname before SDK confirms.

---

## Changelog

| Date | Update |
| --- | --- |
| 2026-12-05 | NG-00 documents created; progress ledger initialized |