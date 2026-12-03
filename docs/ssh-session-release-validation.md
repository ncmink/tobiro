# SSH Session release validation

Embedded **golang.org/x/crypto/ssh** only — no system `ssh` on the connection path.

## 2026-12-03 local release decision: NO-GO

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

The embedded client's shared jump-channel open cannot be interrupted at the protocol level before the peer answers without closing the shared transport. The waiting caller is cancellable, but the library goroutine can remain until the prerequisite closes. Do not claim complete leak-free cancellation. Verify the remaining live and Wails UI cases before release. Local agent authentication does not expose a forwarding channel. PQC describes KEX on one hop, not authentication or an entire route; rekey telemetry is observational, not exhaustive.