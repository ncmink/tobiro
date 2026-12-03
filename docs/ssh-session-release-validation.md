# SSH Session release validation

Embedded **golang.org/x/crypto/ssh** only — no system `ssh` on the connection path.

## 2026-12-03 final live acceptance: **NO-GO**

macOS arm64, packaged `bin/Tobiro.app` (go1.26.11, x/crypto v0.59.0). No server configuration was changed. Server-side firewall or `sshd` diagnostic output was **not attached** to this acceptance request; the EC2 connectivity analysis below is from client observations and embedded lab tests only.

### EC2 connectivity investigation (`54.151.138.172:22`)

| Observation | Stage | Interpretation |
| --- | --- | --- |
| Burst of ten immediate TCP connects (earlier run): six completed in ~0.1s with banner `SSH-2.0-OpenSSH_10.2p1 Ubuntu-2ubuntu3.8`; four failed at **TCP connect** after 10s with no banner | TCP | After a burst, new SYNs were not answered. This is **not** a Tobiro handshake or auth failure. |
| Single TCP probe after quiet period (21:55): banner in ~0.10s | TCP | Connectivity restored without server changes. |
| Paced embedded lab (`TestRequirePQCLab`, ≥60s between driver invocations, no banner loops): six policy×manager cases below | Full handshake + auth | All reached authentication and recorded negotiated metadata. |

**Not proven without server logs:** which mechanism dropped the burst (UFW `limit`, `fail2ban`, `sshd` `MaxStartups`/`PerSourcePenalties`, AWS NACL/SG, or another path). Earlier failures during a **continuous** matrix are explained by **TCP-stage** blocking after connection churn, not by algorithm downgrade.

### EC2 policy matrix (automated embedded managers, existing pin + key)

| Policy | SSH Session | SSH Tunnel | Negotiated KEX (both) | Auth |
| --- | --- | --- | --- | --- |
| Require PQC | **PASS** (earlier run) | **PASS** (earlier run) | `mlkem768x25519-sha256`, host `ecdsa-sha2-nistp256`, cipher `aes128-gcm@openssh.com` both ways | **PASS** (pinned key) |
| Prefer PQC | **PASS** (earlier run) | **PASS** (earlier run) | same as Require | **PASS** |
| Automatic | **PASS** (2026-12-03 21:55) | **PASS** (21:56) | `mlkem768x25519-sha256` | **PASS** |
| Custom ML-KEM | **PASS** (21:57) | **PASS** (21:58) | `mlkem768x25519-sha256` | **PASS** |
| Custom X25519 | **PASS** (21:59) | **PASS** (22:00) | `curve25519-sha256` (classical on ML-KEM-capable server) | **PASS** |

Session cases requested PTY, resize and a write; tunnels connected and disconnected cleanly (no remote forward exercised in this lab).

### Synology (`mink-nas`)

| Case | Status |
| --- | --- |
| Entire matrix (Automatic / Prefer / Require / Custom ML-KEM / Custom X25519 × Session + Tunnel) | **BLOCKED** — operator chose to skip live NAS tests; identity and independently verified SHA256 fingerprints were not supplied. |

### Wails desktop (`bin/Tobiro.app`)

| Case | Status |
| --- | --- |
| Unknown host approval (verified fingerprint) | **NOT RUN** — Cursor Computer Use blocked (Accessibility + Screen Recording off). |
| Changed host key rejection (isolated fixture) | **NOT RUN** (same) |
| Interactive terminal, Unicode/UTF-8, resize, Ctrl+C/D, full-screen TUI | **NOT RUN** (same) |
| Disconnect, reconnect, stale event rejection, security metadata in UI | **NOT RUN** (same) |

Isolated trust-dialog styling was checked earlier with `node tests/ssh-trust-themes.mjs` (4/4); that is **not** a substitute for desktop E2E.

### Code / jump P0 (unchanged this acceptance pass)

**PASS** under `-race`: isolated jump cancellation, multi-hop stalls, per-hop security, forward open bound; full `go test -race ./...`, vet, govulncheck (0 reachable).

### Production verdict

**NO-GO** — embedded SSH behaviour and EC2 lab matrix are satisfied; **Wails desktop acceptance** and **Synology live acceptance** remain open. Do not publish until desktop E2E is executed on `bin/Tobiro.app` and NAS identity plus fingerprints are confirmed (or explicitly waived with written risk acceptance).

---

## 2026-12-03 isolated jump transport (code gate — closed)

Observed results for the isolated jump change. macOS arm64, Go 1.26.11, x/crypto v0.59.0. No remote configuration was changed.

- Root cause (source-confirmed): in x/crypto v0.59.0 `mux.openChannel` waits on the channel's reply queue, which only `chanList.dropAll` closes when the transport ends. `Client.DialContext` returns on cancellation but leaves `Dial` running; `chanConn` deadlines always fail. A stalled open on a borrowed jump client could therefore only be stopped by closing the user's jump tunnel.
- Fix: every dependent connection authenticates its own transport per hop (`internal/sshtunnel/jumpchain.go`), using the jump profile's own account, trust, KEX policy and Require check. The user's jump tunnel is never borrowed, so the attempt may close what it owns. Limits: depth 8, 8 concurrent establishments, 32 isolated transports, 64 pending opens per forwarder; each refuses with an actionable error instead of queueing.
- PASS under `-race`, repeated: `TestStalledJumpCancellationIsIsolated` (stalled `direct-tcpip` on the jump; 5 cancel cycles; owned transports, pending opens and workers equal the pre-attempt baseline after every cycle, and the jump server drops the cancelled connection; sibling session B, the jump tunnel's forward and an unrelated tunnel keep passing traffic); `TestMultiHopStallsAreCancelled` (Jump A → Jump B → target, stalled at the first jump, the intermediate jump and the target handshake, 3 cycles each); `TestIsolatedJumpEnforcesPerHopSecurity` (changed jump key, Require on a classical jump, foreign jump account, disconnected jump, depth limit); `TestStalledForwardOpensAreBounded`.
- Mutation check: removing the owned-transport close on cancel makes the stalled-jump test fail with `Pending:1 Workers:2` above baseline.
- PASS: `go test ./...`, `go test -race ./...`, `go vet ./...`, govulncheck (0 reachable; the two `golang.org/x/mod` advisories, GO-2026-6179 and GO-2026-6180, are in `sumdb`/`sumdb/tlog`; the binary links only `golang.org/x/mod/semver` through the Wails updater), 33/33 frontend tests, `vue-tsc`, Vite build, Wails bindings, `wails3 package`, `codesign --verify --strict` (ad hoc), `go version -m` shows go1.26.11.
- Independent review: two findings fixed. A channel open that succeeds as the attempt is cancelled is now closed. A jump whose session is no longer connected at the same generation after the open is now refused. The router already disconnects dependents before their jump; this is the backstop.
- EC2 churn note: see **final live acceptance** above for paced Automatic / Custom results and TCP-stage analysis.

## Earlier 2026-12-03 local release decision: NO-GO

These are observed results, not a checklist of commands to run. macOS arm64, Go 1.26.11, x/crypto v0.59.0, Wails v3.0.0-beta.9. No remote configuration or installed application was changed.

- PASS: `go test ./...`, `go test -race ./...`, `go vet ./...`. An earlier race run identified unsynchronized state in the access test rig; another overlapped Vite replacing its embedded assets. Both were corrected for the final run.
- PASS: `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`: zero reachable findings; two advisories in required modules outside the analyzed call graph. This does not cover every OS/build tag. The original Go 1.26.6 scan did **not** pass.
- PASS: `node --test 'src/**/*.test.ts'` (33/33); `npm run build` (`vue-tsc --noEmit` and Vite); project Wails binding generation and native desktop build. `go version -m bin/Tobiro` confirmed the compiler and SSH dependency versions above.
- PASS: local `bin/Tobiro.app` packaged and `codesign --verify --strict` checked (ad hoc, not release signing). `node tests/ssh-trust-themes.mjs` rendered the actual unknown-host and changed-key dialogs with the production stylesheet in isolated Chrome: 4/4 light/dark cases showed the address, algorithm, fingerprint and warning with distinct visible backgrounds. This does not exercise a live Wails prompt.
- PASS (isolated fixtures): stalled TCP banner, authentication, host approval, PTY and shell requests; slow consumer; stale input, resize, ack and close following reconnection; shutdown; conflicting/marked/hashed trust imports; keyboard-interactive bounds and missing prompter; Require rejection on a classical-only fixture and Custom X25519 rejection on a strict ML-KEM fixture.
- Partial manual evidence: the operator reported an interactive EC2 Automatic session with ML-KEM, ECDSA P-256 and AES-128-GCM both ways. This is not a full pass.
- PASS (live, automated): EC2 Require and Prefer, both SSH Session and SSH Tunnel, checked existing pin, authenticated and negotiated `mlkem768x25519-sha256`, `ecdsa-sha2-nistp256` and `aes128-gcm@openssh.com` in both directions. Session requested a PTY/shell, resized and wrote a newline; both managers disconnected. No tunnel forwarding destination or TUI rendering was validated by these lab assertions.
- FAIL: continuous EC2 matrix timed out. Automatic encountered a transport/handshake timeout; a separate Custom ML-KEM run encountered a TCP dial timeout. Custom X25519 timed out on both managers in its isolated live run. None is evidence of a negotiated downgrade. Do not count unexecuted subtests as passing.
- BLOCKED: Synology authenticated matrix. A saved NAS profile requires another connection and has no matching pin in the application-owned store. Its identity as the specified DSM lab is not independently established. Do not import trust or approve the first key merely to run tests.
- NOT RUN as live acceptance cases: deliberately rejected login, cancellation and dependency failure on both labs, manual resize/full-screen TUI, and a full Wails trust/terminal round trip. No deliberately wrong credentials were sent to a NAS account.

## Independent review disposition

Separate defensive source review completed. Confirmed and addressed: Require now refuses missing negotiated metadata; SSH keyboard-interactive answers are masked; sensitive trust/approval bindings check the main caller window. Review also flagged cancellation, permissions and missing stale-generation coverage: startup is explicitly bounded by context/deadline and owned transport closure, atomic temp files are owner-only, and the reconnect and backpressure fixtures exercise stale operations. A duplicate connect does not supersede a healthy active PTY. This is not independent sign-off on the final binary.

## Still blocking release

Shared-jump cancellation is resolved by isolated transports and proven against loopback fixtures. **Still blocking release:** Wails desktop E2E on `bin/Tobiro.app`, and Synology live matrix (BLOCKED this cycle). EC2 embedded policy matrix is complete. An isolated hop costs one extra SSH authentication per dependent connection; burst connection tests can hit server-side rate limits at the TCP stage. PQC describes KEX on one hop, not authentication or an entire route.