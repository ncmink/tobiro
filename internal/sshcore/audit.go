package sshcore

// Structured audit event names for the activity log (no secrets).
const (
	EventConnectionStarted       = "ssh.connection.started"
	EventConnectionAuthenticated = "ssh.connection.authenticated"
	EventConnectionClosed        = "ssh.connection.closed"
	EventHostKeyVerification     = "ssh.host_key.verification_required"
	EventHostKeyVerified         = "ssh.host_key.verified"
	EventHostKeyMismatch         = "ssh.host_key.mismatch"
	EventKexNegotiated           = "ssh.kex.negotiated"
	EventKexClassicalFallback    = "ssh.kex.classical_fallback"
	EventPolicyRejected          = "ssh.policy.rejected"
	EventAuthenticationFailed    = "ssh.authentication.failed"
)
