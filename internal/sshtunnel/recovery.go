package sshtunnel

import (
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"tobiro/internal/domain"
)

// Audit events for SSH tunnel auto recovery (activity log, no secrets).
const (
	EventTransportLost      = "ssh.tunnel.transport_lost"
	EventRecoveryStarted    = "ssh.tunnel.recovery_started"
	EventRecoveryWaiting    = "ssh.tunnel.recovery_waiting"
	EventRecoveryAttempt    = "ssh.tunnel.recovery_attempt"
	EventRecoverySucceeded  = "ssh.tunnel.recovery_succeeded"
	EventRecoveryFailed     = "ssh.tunnel.recovery_failed"
	EventRecoveryBlocked    = "ssh.tunnel.recovery_blocked"
	EventRecoveryCancelled  = "ssh.tunnel.recovery_cancelled"
)

const maxConcurrentRecoveries = 4

var recoverySlots = make(chan struct{}, maxConcurrentRecoveries)

func acquireRecoverySlot() (release func(), ok bool) {
	select {
	case recoverySlots <- struct{}{}:
		return func() { <-recoverySlots }, true
	default:
		return nil, false
	}
}

func recoverableFailure(kind FailureKind) bool {
	switch kind {
	case FailAuth, FailHostKeyChanged, FailHostKeyUnknown, FailPolicy, FailLocalPortInUse:
		return false
	default:
		return kind == "" || kind == FailUnreachable || kind == FailRemoteRefused
	}
}

func recoveryDelay(initial, max time.Duration, attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := time.Duration(float64(initial) * math.Pow(2, float64(attempt-1)))
	if delay > max {
		delay = max
	}
	// Jitter up to 25% without exceeding max.
	jitter := time.Duration(rand.Int64N(int64(delay)/4 + 1))
	if delay+jitter > max {
		return max
	}
	return delay + jitter
}

// recoveryClock allows tests to inject time.
type recoveryClock struct {
	mu  sync.Mutex
	now func() time.Time
}

func (c *recoveryClock) Now() time.Time {
	c.mu.Lock()
	fn := c.now
	c.mu.Unlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

func clearNegotiatedSecurity(onSecurity securitySink) {
	if onSecurity == nil {
		return
	}
	onSecurity(domain.SSHConnectionSecurity{
		Status: domain.SSHKexUnknown,
		Policy: domain.SSHPolicyAutomatic,
	})
}