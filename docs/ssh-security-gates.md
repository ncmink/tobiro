# SSH security gates (mandatory)

This document tracks the approved architecture conditions and Phase 0 outcomes.

## Phase 0 — dependency audit (done)

| Check | Result |
| --- | --- |
| `go list -m golang.org/x/crypto` | **v0.59.0** (was v0.53.0) |
| GO-2026-6354 / CVE-2026-78662 | Fixed in ≥ v0.56.0 |
| GO-2026-6355 / CVE-2026-56855 | Fixed in ≥ v0.56.0 |
| `govulncheck ./...` | Local Go 1.26.6 scan reported 12 reachable standard-library advisories. On Go 1.26.11 the full scan reported 0 reachable; 2 module-level findings outside the call graph. Release workflow selects Go 1.26.11. See validation log for scope. |

Release gate: `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` must show no **reachable** unmitigated SSH vulns in client code.

## Policy baseline

| Policy | Behaviour |
| --- | --- |
| Automatic | Explicit Tobiro secure KEX list (PQC when implemented, then permitted classical). **Not** library nil defaults. |
| Prefer PQC | PQC then permitted classical (no `InsecureAlgorithms`) |
| Require PQC | Implemented PQC only; fails closed if none |
| Custom | Validated list; rejects unknown/insecure |

`FIPSOnly` is never inferred from missing PQC.

## Host trust

- Default store: `{UserConfigDir}/tobiro/ssh_known_hosts` (not `~/.ssh/known_hosts`).
- Import is explicit in Settings. The entire transaction is refused on malformed, hashed, wildcard, negated, CA, revoked or conflicting records in either file. Exact duplicates are ignored; exact aliases are split without extending trust, and nonstandard ports stay bound. Conflicts require separate review, never automatic replacement.
- TOFU approval does not remove first-connection MITM risk without out-of-band fingerprint verification.

## Deferred (not in first release)

- SSH agent **forwarding** (local agent auth via ssh-agent remains).
- SFTP, key migration manager, PQ signatures not in embedded backend.

## Remaining risks / limitations

- Algorithm telemetry may not observe all rekeys.
- Auth method on session may be Unknown when the library does not report success detail.
- Live labs: EC2 Ubuntu PQC matrix **PASS** (see validation log). Synology **BLOCKED** this cycle. Wails desktop acceptance **NOT RUN** (enable Cursor Computer Use permissions and re-run).
- A passing package scan is not release approval: target-platform UI validation and live lab gates must also pass.
- Jump isolation gate: `go test -race -run 'Jump|MultiHop|StalledForward' ./internal/sshsession ./internal/sshtunnel` must pass. Those tests require jump resources (`sshtunnel.CurrentJumpStats`) and fixture server connections to return to baseline after each cancelled stall, and sibling sessions and unrelated tunnels to keep passing traffic.
- Reviewed module findings: GO-2026-6179 and GO-2026-6180 (`golang.org/x/mod` sumdb/tlog) are unreachable; only `golang.org/x/mod/semver` is linked, via the Wails updater. Re-check when Wails or `x/mod` changes.