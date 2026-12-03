package sshtunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
)

// The timings the supervisor runs on. They are variables so a test can watch a
// tunnel die and repair itself in a moment rather than in half a minute.
var (
	// keepaliveInterval is how often the tunnel asks the server whether it is
	// still there. A laptop that slept, a VPN that dropped underneath, or a
	// server that rebooted all look identical from here: the connection stops
	// answering and nothing tells us.
	keepaliveInterval = 15 * time.Second

	// keepaliveTimeout bounds one such question, so a wedged connection is
	// noticed rather than waited on.
	keepaliveTimeout = 10 * time.Second

	// redialMin/redialMax bound the backoff between attempts to repair a
	// tunnel that went down on its own.
	redialMin = 2 * time.Second
	redialMax = 30 * time.Second
)

// stateSink receives the transitions the supervisor drives, so the manager can
// apply them to the session table without this file knowing about sessions.
type stateSink func(state domain.ConnectionState, detail string)
type securitySink func(domain.SSHConnectionSecurity)

// tunnel is one live SSH connection and the listeners it feeds.
//
// The listeners outlive any single connection. When the server goes away, the
// ports stay bound and the supervisor redials underneath them, so a client
// holding the endpoint — kubectl, Biebie Kube, a browser — sees a connection
// refused for a few seconds instead of losing the address entirely.
type dialConnFunc func(ctx context.Context) (net.Conn, string, error)
type configFactory func(context.Context) (*ssh.ClientConfig, *verifier, error)

// tunnelHooks wires auto recovery into an existing supervisor without a second manager.
type tunnelHooks struct {
	settings        func() domain.AutoRecoverySettings
	wantConnected   func() bool
	publishRecovery func(*domain.TunnelRecoveryStatus)
	onRecovered     func([]domain.PortForward)
	audit           func(event string)
}

type tunnel struct {
	profile    domain.VPNProfile
	config     *ssh.ClientConfig
	configFor  configFactory
	log        *logging.Logger
	onState    stateSink
	onSecurity securitySink
	hooks      tunnelHooks

	dialConn dialConnFunc

	lastAlgos ssh.NegotiatedAlgorithms
	verified  *atomic.Pointer[string]
	hasAlgos  bool
	gate      *prerequisiteGate

	mu         sync.Mutex
	client     *ssh.Client
	forwarders []*forwarder
	closed     bool

	cancel   context.CancelFunc
	done     chan struct{}
	retryNow chan struct{}

	missedKeepalives int
	recoveryAttempt  int
	backoff          time.Duration
	stableAt         time.Time
	keepaliveBusy    atomic.Bool
	clock            recoveryClock
}

// open dials the server, binds every forward, and starts supervising.
//
// The first dial is synchronous on purpose: a bad password or an unaccepted
// host key is the user's own next action, and reporting it as a failed connect
// is far more useful than a connection that claims to be coming up forever.
func open(ctx context.Context, profile domain.VPNProfile, configFor configFactory, log *logging.Logger, onState stateSink, onSecurity securitySink, dialConn dialConnFunc, gate *prerequisiteGate, hooks tunnelHooks) (*tunnel, error) {
	settings := hooks.settings()
	initial := time.Duration(settings.InitialRetryDelaySeconds) * time.Second
	if initial == 0 {
		initial = redialMin
	}
	t := &tunnel{
		profile:    profile,
		configFor:  configFor,
		log:        log,
		onState:    onState,
		onSecurity: onSecurity,
		dialConn:   dialConn,
		gate:       gate,
		hooks:      hooks,
		done:       make(chan struct{}),
		retryNow:   make(chan struct{}, 1),
		backoff:    initial,
	}

	client, err := t.dial(ctx, nil)
	if err != nil {
		return nil, err
	}
	t.client = client

	forwarders, err := listen(profile.SSH.Forwards, t.dialRemote, log)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	t.forwarders = forwarders
	// A refused remote target is recorded on that forward. The listeners stay
	// up so the service can appear later without tearing the SSH session down.
	probeRemotes(forwarders, t.dialRemote)

	// The supervisor gets its own context: it has to outlive the connect call,
	// which returns as soon as the tunnel is up.
	superviseCtx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	t.stableAt = time.Now()
	go t.supervise(superviseCtx)

	return t, nil
}

func (t *tunnel) dial(ctx context.Context, hostKey *verifier) (*ssh.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	policy := t.profile.SSH.Security.Policy
	if t.onSecurity != nil {
		t.onSecurity(domain.NegotiatingSecurity(policy))
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if t.gate != nil {
		block, detail := t.gate.evaluate()
		if detail != "" {
			t.onState(domain.StateConnecting, detail)
		}
		if block {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, failf(FailUnreachable, "%s", detail)
		}
	}

	base := t.config
	if t.configFor != nil {
		var err error
		base, hostKey, err = t.configFor(ctx)
		if err != nil {
			return nil, err
		}
	}
	conn, address, err := t.dialConn(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, failf(FailUnreachable, "reach %s: %w", address, err)
	}

	// Closing the TCP conn is the only way to abort an in-flight handshake when
	// the user disconnects mid-connect.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	var guard handshakeGuard
	if hostKey != nil {
		hostKey.SetHandshakeGuard(&guard)
	}
	guard.bind(conn)
	defer guard.stop()

	config := *base
	fp := new(atomic.Pointer[string])
	if verify := config.HostKeyCallback; verify != nil {
		config.HostKeyCallback = func(host string, addr net.Addr, key ssh.PublicKey) error {
			if err := verify(host, addr, key); err != nil {
				return err
			}
			hash := ssh.FingerprintSHA256(key)
			fp.Store(&hash)
			return nil
		}
	}
	var allowed, partial []string
	config.AuthCallback = func(c *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
		allowed = c.AllowedMethods
		partial = c.PartialSuccessMethods
		return nil, nil
	}

	sshConn, channels, requests, err := ssh.NewClientConn(conn, address, &config)
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var ne *ssh.AlgorithmNegotiationError
		if errors.As(err, &ne) && ne.What == "key exchange" {
			wrapped := wrapKexNegotiationError(policy, err)
			if t.onSecurity != nil {
				t.onSecurity(securityFailed(policy, domain.SSHKexPolicyRejected, wrapped))
			}
			return nil, wrapped
		}
		if KindOf(err) != "" {
			return nil, err
		}
		if hint := AuthMismatchHint(config.User, allowed, partial, err); hint != "" {
			return nil, fail(FailAuth, fmt.Errorf("authenticate to %s: %s", address, hint))
		}
		return nil, fail(FailAuth, fmt.Errorf("authenticate to %s: %w", address, err))
	}

	client := ssh.NewClient(sshConn, channels, requests)
	meta, ok := sshConn.(ssh.AlgorithmsConnMetadata)
	if !ok {
		if err := enforceRequirePQC(policy, ""); err != nil {
			_ = client.Close()
			if t.onSecurity != nil {
				t.onSecurity(securityFailed(policy, domain.SSHKexPolicyRejected, err))
			}
			return nil, err
		}
		if t.onSecurity != nil {
			t.onSecurity(securityFailed(policy, domain.SSHKexUnknown, errors.New("negotiated algorithms unavailable")))
		}
		return client, nil
	}
	algos := meta.Algorithms()
	if err := enforceRequirePQC(policy, algos.KeyExchange); err != nil {
		_ = client.Close()
		if t.onSecurity != nil {
			t.onSecurity(securityFailed(policy, domain.SSHKexPolicyRejected, err))
		}
		return nil, err
	}
	sec := securityFromNegotiated(policy, algos)
	sec.ClientAuthenticated = true
	if hash := fp.Load(); hash != nil {
		sec.VerifiedHostFingerprint = *hash
	}
	t.mu.Lock()
	t.verified = fp
	t.lastAlgos = algos
	t.hasAlgos = true
	t.mu.Unlock()
	if t.onSecurity != nil {
		t.onSecurity(sec)
	}
	return client, nil
}

// dialRemote opens a channel to an address inside the customer network, using
// whichever connection is current.
func (t *tunnel) dialRemote(address string) (net.Conn, error) {
	t.mu.Lock()
	client := t.client
	t.mu.Unlock()

	if client == nil {
		return nil, errors.New("the tunnel is down; it is being reconnected")
	}
	return client.Dial("tcp", address)
}

// supervise keeps the tunnel alive until it is closed.
func (t *tunnel) supervise(ctx context.Context) {
	defer close(t.done)

	for {
		if !t.watch(ctx) {
			return
		}
		settings := t.hooks.settings()
		if !settings.Enabled || (t.hooks.wantConnected != nil && !t.hooks.wantConnected()) {
			t.audit(EventTransportLost)
			clearNegotiatedSecurity(t.onSecurity)
			t.onState(domain.StateFailed, "transport lost")
			t.dropTransport()
			return
		}
		t.audit(EventRecoveryStarted)
		if !t.repair(ctx, settings) {
			return
		}
	}
}

// watch polls the current connection until it stops answering. It reports
// whether the caller should try to repair the tunnel, which is false when the
// tunnel was closed deliberately.
func (t *tunnel) watch(ctx context.Context) bool {
	settings := t.hooks.settings()
	interval := keepaliveInterval
	if settings.Enabled && settings.KeepaliveIntervalSeconds > 0 {
		interval = time.Duration(settings.KeepaliveIntervalSeconds) * time.Second
	}
	timeout := keepaliveTimeout
	if interval/2 > timeout {
		timeout = interval / 2
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.retryNow:
			continue
		case <-ticker.C:
			if err := t.keepalive(timeout); err != nil {
				if t.isClosed() {
					return false
				}
				t.missedKeepalives++
				limit := settings.MaxMissedKeepalives
				if !settings.Enabled || limit <= 0 {
					limit = 1
				}
				if t.missedKeepalives < limit {
					continue
				}
				t.log.Warn("Tunnel to %s stopped answering: %v", t.profile.Endpoint(), err)
				t.audit(EventTransportLost)
				clearNegotiatedSecurity(t.onSecurity)
				t.onState(domain.StateDegraded, "transport lost")
				return true
			}
			t.missedKeepalives = 0
			if !t.stableAt.IsZero() && t.clock.Now().Sub(t.stableAt) > time.Minute {
				t.recoveryAttempt = 0
				t.backoff = time.Duration(settings.InitialRetryDelaySeconds) * time.Second
			}
		}
	}
}

// keepalive asks the server a question it is required to answer. The reply is
// meaningless; only the fact that one arrived matters.
func (t *tunnel) keepalive(timeout time.Duration) error {
	if !t.keepaliveBusy.CompareAndSwap(false, true) {
		return nil
	}
	defer t.keepaliveBusy.Store(false)

	t.mu.Lock()
	client := t.client
	t.mu.Unlock()
	if client == nil {
		return errors.New("no connection")
	}

	result := make(chan error, 1)
	go func() {
		result <- keepaliveRequest(client)
	}()

	select {
	case err := <-result:
		t.maybeNotifyRekey(client)
		return err
	case <-time.After(timeout):
		_ = client.Close()
		t.mu.Lock()
		if t.client == client {
			t.client = nil
		}
		t.mu.Unlock()
		return errors.New("the server did not answer a keepalive")
	}
}

func keepaliveRequest(client *ssh.Client) error {
	replied, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
	if err == nil {
		return nil
	}
	if replied {
		return nil
	}
	// A negative reply still proves the peer answered.
	msg := err.Error()
	if strings.Contains(msg, "unhandled") || strings.Contains(msg, "failure") {
		return nil
	}
	return err
}

func (t *tunnel) maybeNotifyRekey(client *ssh.Client) {
	if t.onSecurity == nil {
		return
	}
	algos, ok := negotiatedFromClient(client)
	if !ok {
		return
	}
	t.mu.Lock()
	changed := !t.hasAlgos || !algorithmsEqual(t.lastAlgos, algos)
	if changed {
		t.lastAlgos = algos
		t.hasAlgos = true
	}
	t.mu.Unlock()
	if !changed {
		return
	}
	if err := enforceRequirePQC(t.profile.SSH.Security.Policy, algos.KeyExchange); err != nil {
		t.onSecurity(securityFailed(t.profile.SSH.Security.Policy, domain.SSHKexPolicyRejected, err))
		return
	}
	sec := securityFromNegotiated(t.profile.SSH.Security.Policy, algos)
	sec.ClientAuthenticated = true
	t.mu.Lock()
	if t.verified != nil {
		if hash := t.verified.Load(); hash != nil {
			sec.VerifiedHostFingerprint = *hash
		}
	}
	t.mu.Unlock()
	t.onSecurity(sec)
}

func (t *tunnel) dropTransport() {
	t.mu.Lock()
	client := t.client
	t.client = nil
	t.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
}

func (t *tunnel) audit(event string) {
	if t.hooks.audit != nil {
		t.hooks.audit(event)
	}
}

// nudgeRecovery wakes a waiting supervisor to retry immediately.
func (t *tunnel) nudgeRecovery() {
	select {
	case t.retryNow <- struct{}{}:
	default:
	}
}

// repair redials with backoff until the tunnel is up again or it is closed.
func (t *tunnel) repair(ctx context.Context, settings domain.AutoRecoverySettings) bool {
	t.dropTransport()
	initial := time.Duration(settings.InitialRetryDelaySeconds) * time.Second
	maxDelay := time.Duration(settings.MaxRetryDelaySeconds) * time.Second
	if initial == 0 {
		initial = redialMin
	}
	if maxDelay == 0 {
		maxDelay = redialMax
	}
	if t.backoff == 0 {
		t.backoff = initial
	}

	for {
		if t.isClosed() || (t.hooks.wantConnected != nil && !t.hooks.wantConnected()) {
			t.audit(EventRecoveryCancelled)
			return false
		}
		if !t.hooks.settings().Enabled {
			t.audit(EventRecoveryCancelled)
			return false
		}

		if block, detail := t.waitForPrerequisites(ctx); block {
			t.audit(EventRecoveryWaiting)
			t.onState(domain.StateRecoveryWaiting, detail)
			t.publish(&domain.TunnelRecoveryStatus{
				Attempt:          t.recoveryAttempt,
				LastDisconnect:     "transport lost",
				DependencyDetail: detail,
			})
			select {
			case <-ctx.Done():
				return false
			case <-t.retryNow:
				continue
			case <-time.After(2 * time.Second):
				continue
			}
		}

		release, ok := acquireRecoverySlot()
		if !ok {
			select {
			case <-ctx.Done():
				return false
			case <-t.retryNow:
			case <-time.After(2 * time.Second):
			}
			continue
		}

		t.recoveryAttempt++
		next := t.clock.Now().Add(t.backoff)
		t.publish(&domain.TunnelRecoveryStatus{Attempt: t.recoveryAttempt, NextRetryAt: &next, LastDisconnect: "transport lost"})
		t.onState(domain.StateRecovering, "reconnecting")
		t.audit(EventRecoveryAttempt)

		client, err := t.dial(ctx, nil)
		release()
		if err == nil {
			t.mu.Lock()
			if t.closed {
				t.mu.Unlock()
				_ = client.Close()
				return false
			}
			t.client = client
			t.mu.Unlock()
			for _, f := range t.forwarders {
				if f.stopped.Load() {
					err = errors.New("a local forwarder stopped")
					_ = client.Close()
					t.dropTransport()
					break
				}
			}
		}
		if err == nil {
			now := t.clock.Now()
			t.stableAt = now
			t.recoveryAttempt = 0
			t.backoff = initial
			last := now
			t.publish(&domain.TunnelRecoveryStatus{LastRecoveryAt: &last})
			t.audit(EventRecoverySucceeded)
			t.log.Info("Tunnel to %s is back up", t.profile.Endpoint())
			t.onState(domain.StateConnected, "reconnected")
			if t.hooks.onRecovered != nil {
				t.hooks.onRecovered(specs(t.forwarders))
			}
			return true
		}

		kind := KindOf(err)
		if !recoverableFailure(kind) {
			reason := t.log.Redact(err.Error())
			t.audit(EventRecoveryBlocked)
			t.onState(domain.StateRecoveryBlocked, reason)
			t.publish(&domain.TunnelRecoveryStatus{Attempt: t.recoveryAttempt, BlockedReason: reason, LastDisconnect: "transport lost"})
			select {
			case <-ctx.Done():
				return false
			case <-t.retryNow:
				t.backoff = initial
				continue
			}
		}

		if t.isClosed() {
			return false
		}
		t.log.Warn("Could not reconnect to %s, retrying in %s: %v", t.profile.Endpoint(), t.backoff, err)
		t.audit(EventRecoveryFailed)

		select {
		case <-ctx.Done():
			return false
		case <-t.retryNow:
		case <-time.After(t.backoff):
		}
		t.backoff = recoveryDelay(initial, maxDelay, t.recoveryAttempt)
	}
}

func (t *tunnel) publish(status *domain.TunnelRecoveryStatus) {
	if t.hooks.publishRecovery != nil {
		t.hooks.publishRecovery(status)
	}
}

func (t *tunnel) isClosed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

// alive reports whether the tunnel still exists in any useful sense: it was not
// closed, its supervisor is still running (so it will redial after a drop), and
// every local port is still being served. A tunnel that fails this is only a
// map entry, and must not be taken as proof that a session is up.
func (t *tunnel) alive() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	select {
	case <-t.done:
		return false
	default:
	}
	for _, f := range t.forwarders {
		if f.stopped.Load() {
			return false
		}
	}
	return true
}

// forwards reports what this tunnel is lending.
func (t *tunnel) forwards() []domain.PortForward {
	t.mu.Lock()
	defer t.mu.Unlock()
	return specs(t.forwarders)
}

// close releases the local ports and the connection. It is safe to call twice.
func (t *tunnel) waitForPrerequisites(ctx context.Context) (block bool, detail string) {
	if t.gate == nil {
		return false, ""
	}
	for {
		block, detail = t.gate.evaluate()
		if detail != "" {
			t.onState(domain.StateConnecting, detail)
		}
		if !block {
			return false, detail
		}
		select {
		case <-ctx.Done():
			return true, detail
		case <-time.After(2 * time.Second):
		}
	}
}

func (t *tunnel) close() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	client := t.client
	t.client = nil
	forwarders := t.forwarders
	t.forwarders = nil
	cancel := t.cancel
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	closeAll(forwarders)
	if client != nil {
		_ = client.Close()
	}
	<-t.done
}
