# SSH security threat model (Tobiro)

Tobiro reaches remote networks through embedded **Go `golang.org/x/crypto/ssh`** (in-process). There is no system `ssh` binary on the connection path for tunnels or sessions in this release.

## Scope

| Surface | Notes |
| --- | --- |
| SSH Tunnel | Local port forwards via embedded client |
| SSH Session | Interactive remote PTY via embedded client |
| Accounts | OS credential store (Keychain / Credential Manager / libsecret) |
| `{UserConfigDir}/tobiro/ssh_known_hosts` | Application-owned trust store; optional import from `~/.ssh/known_hosts` |
| Wails IPC | Vue ↔ Go bindings and runtime events |
| Terminal UI | xterm.js; remote bytes treated as untrusted |
| Dependency chain | VPN → SSH tunnel jump → SSH session |

## Threats (summary)

| Threat | Attack surface | Existing protection | Mitigation (this program) | Residual risk | Tests |
| --- | --- | --- | --- | --- | --- |
| MITM | Network path to SSH server | Mandatory `HostKeyCallback`; no `InsecureIgnoreHostKey` | TOFU prompt; changed-key blocked + review UI; atomic known_hosts updates | User may accept wrong fingerprint | hostkey, replace, manager tests |
| HNDL (harvest now, decrypt later) | Long-lived ciphertext | Classical KEX today on many servers | PQC policies (Automatic/Prefer/Require/Custom); negotiated metadata in UI | Host/user auth remain classical; not “quantum safe” end-to-end | kexpolicy, negotiation |
| Crypto downgrade | KEX negotiation | Policy lists validated against `SupportedAlgorithms()` | Require blocks non-PQC post-handshake; no retry with weaker list | Server-only classical under Prefer shows amber | negotiation, manager |
| Host key impersonation | Wrong server at address | known_hosts + fingerprints | Refuse changed keys without explicit replace | Compromised `known_hosts` file | replace tests |
| Credential theft | Logs, export, IPC | `Logger.Redact`, no secrets in JSON | Protect() for connect scope; no terminal logging default | Memory dump, malware on endpoint | redaction tests |
| SSH agent abuse | Local agent socket | Optional local authentication only | Per-dial socket closed on attempt completion; no forwarded agent channel or setting | Compromised local agent or desktop | Forwarding is deferred; restricted forwarding would require a separate threat model and review |
| Malicious terminal output | PTY stream | Not HTML-rendered | xterm only; block OSC 52; validate links; paste confirmation | Social engineering | frontend tests |
| Command / option injection | Host, user, paths | Regex validation on profiles | No shell for SSH; structured `ClientConfig` only | Malicious jump profile ID | domain validation |
| OpenSSH config injection | N/A for embedded | No `ssh` process | Cannot inherit `Include`/`ProxyCommand` from user ssh config | Future native backend would need audit | documented |
| Dependency bypass | Chain connect | Router raises prerequisites | Failed ancestor blocks child; per-hop security metadata | VPN compromise separate from SSH | router tests |
| IPC abuse | Wails methods | Session-scoped terminal API | Validate profile ownership + payload bounds | Compromised frontend bundle | IPC tests |
| Resource exhaustion | Terminal output | Bounded log + scrollback | Output queues with backpressure | Extreme throughput | session tests |
| Sensitive log exposure | Debug | max 500 entries; redaction | No raw auth payloads in audit events | Local disk of activity log | logger tests |

## Honest limits

- The Wails main window is trusted code in the local user's desktop process. The terminal service checks the Wails-injected caller window and matches profile, runtime UUID and generation to the live resource. A UUID is a correlation handle, not a credential. A compromised main-window bundle could still read displayed output, submit input and approve a host. Peer IPC has no terminal read, write, resize or approval method.
- One unacknowledged 16 KiB output chunk is allowed per PTY; an unresponsive consumer loses its session after the configured I/O timeout. There is no terminal recording. A healthy idle shell does not inherit the establishment timeout.
- Prompt answers are transient, one-shot and matched to a typed request and its context. SSH interactive answers are masked even if a server asks to echo them. Ordinary password auth is separate. A missing trusted prompter refuses keyboard-interactive.
- Session telemetry is initial negotiated metadata; tunnel telemetry is the latest observed sample. Neither polling nor a timestamp proves every rekey was seen. Successful client authentication does not identify its method.
- Trust mutations serialize within this process. A snapshot comparison detects intervening edits but is not an OS-wide lock against a non-cooperating editor racing the final rename. Recovery: stop writers, verify the `.old` snapshot independently, then restore it with owner-only permissions; do not restore a revoked key.
- Dependent connections never borrow the jump host's tunnel. In x/crypto v0.59.0 a channel open can only be abandoned by closing its transport and channel deadlines are unsupported, so each attempt authenticates its own transport per hop with that jump profile's account, pinned key and KEX policy (Require enforced per hop, nothing inherited), and closes only what it owns. Chains are limited to depth 8, 8 concurrent establishments and 32 isolated transports; tunnel forwarders hold at most 64 pending opens. Leak-free cancellation is tested with stalled first, intermediate and target hops.
- Cost: an isolated hop is one more authentication on the jump host per dependent connection, visible to servers with connection-rate limits or audit.

- Only **ML-KEM hybrid** is offerable from the embedded engine; sntrup names are recognized for classification only.
- **Post-Quantum** applies to key exchange, not host-key or user authentication, unless future backends expose PQ signatures.
- A green “PQC hybrid” pill does **not** mean the whole chain (VPN + jump + session) is PQ-protected.

## Live integration targets (manual)

| Environment | Purpose |
| --- | --- |
| Synology DSM 7.4 / OpenSSH 8.2 | Classical-only; Require PQC must fail |
| Ubuntu 26.04 lab (`pqc-ssh-lab`) | ML-KEM negotiation |
| Strict ML-KEM-only server | Custom X25519 rejected under Require |

Automated tests use `internal/sshtunnel/sshtest` only unless a run is explicitly recorded in CI notes.