package sshtunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/session"
)

// ProfileReader is the slice of the profile service this manager needs.
type ProfileReader interface {
	Get(id string) (domain.VPNProfile, error)
	List() []domain.VPNProfile
	RememberCredential(profileID, credentialID string) error
}

// CredentialResolver materialises a credential's secret for one connect call.
type CredentialResolver interface {
	Resolve(credentialID string) (domain.Credential, error)
}

// Prompter lets the manager ask the user something mid-connect and tell the UI
// what happened. It is the same bridge the VPN side prompts for OTP through.
type Prompter interface {
	// ConfirmHostKey asks whether an unrecognised SSH server should be trusted.
	ConfirmHostKey(ctx context.Context, req domain.HostKeyRequest) (bool, error)
	Notify(event string, payload any)
}

// Manager owns every live SSH tunnel in this process.
//
// It mirrors vpn.Manager's surface so the two can sit behind one router, but
// the resemblance stops at the edges: there is no client to detect, no
// capabilities to probe, and no status to read back from anything. A tunnel
// exists exactly as long as this process holds it open, which is why Connect
// and Disconnect here are the whole truth rather than a request to software
// that will decide for itself.
type Manager struct {
	profiles    ProfileReader
	credentials CredentialResolver
	sessions    *session.Manager
	log         *logging.Logger
	prompter    Prompter

	// knownHosts overrides the file host keys are checked against. Empty means
	// the user's own ~/.ssh/known_hosts, which is the point: a server already
	// accepted in a terminal is not asked about again here.
	knownHosts string

	mu         sync.Mutex
	stopped    bool
	tunnels    map[string]*tunnel
	inflight   map[string]context.CancelFunc
	connectGen map[string]uint64

	// desired is true after an explicit Connect until Disconnect clears it.
	desired map[string]bool

	changedKeys map[string]pendingHostKey
}

// NewManager wires the manager.
func NewManager(profiles ProfileReader, credentials CredentialResolver, sessions *session.Manager, log *logging.Logger) *Manager {
	return &Manager{
		profiles:    profiles,
		credentials: credentials,
		sessions:    sessions,
		log:         log,
		tunnels:     make(map[string]*tunnel),
		inflight:    make(map[string]context.CancelFunc),
		connectGen:  make(map[string]uint64),
		desired:     make(map[string]bool),
		changedKeys: make(map[string]pendingHostKey),
	}
}

// SetPrompter installs the UI bridge used to confirm a new host key.
func (m *Manager) SetPrompter(p Prompter) { m.prompter = p }

// SetKnownHosts points host key verification at a file other than the user's.
func (m *Manager) SetKnownHosts(path string) { m.knownHosts = path }

// CanDisconnect reports whether this profile can be torn down programmatically.
func (m *Manager) CanDisconnect(context.Context, domain.VPNProfile) bool { return true }

// Connect raises the tunnel for a profile using one credential UUID.
func (m *Manager) Connect(ctx context.Context, profileID, credentialID string) (domain.VPNSession, error) {
	profile, err := m.profiles.Get(profileID)
	if err != nil {
		return domain.VPNSession{}, err
	}
	if !profile.IsSSHTunnel() {
		return domain.VPNSession{}, fmt.Errorf("connection %q is not an SSH tunnel", profile.Name)
	}
	// A tunnel is created before it is configured, so the first thing to
	// establish is whether there is anything here to dial.
	if err := profile.ReadyToConnect(); err != nil {
		return domain.VPNSession{}, err
	}

	credential := domain.Credential{ProfileID: profileID, AuthMethod: domain.AuthSSHAgent}
	if credentialID != "" {
		credential, err = m.credentials.Resolve(credentialID)
		if err != nil {
			return domain.VPNSession{}, err
		}
		if credential.ProfileID != profileID {
			return domain.VPNSession{}, fmt.Errorf("credential %s does not belong to this connection", credentialID)
		}
	}

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return domain.VPNSession{}, errors.New("SSH tunnel manager is shutting down")
	}
	sess, err := m.sessions.Start(profileID, credential.ID)
	if err != nil {
		m.mu.Unlock()
		return domain.VPNSession{}, err
	}

	connectCtx, gen, endConnect := m.beginConnect(profileID, domain.WithSSHAttempt(ctx, sess))
	delete(m.changedKeys, profileID)
	m.mu.Unlock()
	defer endConnect()

	// The passphrase or password is registered with the logger for the length
	// of this call, so no error text built from it can reach the activity log.
	release := m.log.Protect(credential.Secret)
	defer release()
	releaseLogin := m.log.Protect(credential.LoginPassword)
	defer releaseLogin()

	m.log.Info("Opening SSH tunnel profile=%s endpoint=%s credential=%s",
		profile.Name, profile.EndpointDisplay(), defaultString(credential.ID, "ssh-agent"))

	configFor := func(dialCtx context.Context) (*ssh.ClientConfig, *verifier, error) {
		live, ok := m.sessions.Get(profileID)
		if ok {
			dialCtx = domain.WithSSHAttempt(dialCtx, live)
		} else {
			dialCtx = domain.WithSSHAttempt(dialCtx, sess)
		}
		profile, err := m.profiles.Get(profileID)
		if err != nil {
			return nil, nil, err
		}
		cred := credential
		if credentialID != "" {
			cred, err = m.credentials.Resolve(credentialID)
			if err != nil {
				return nil, nil, err
			}
			if cred.ProfileID != profileID {
				return nil, nil, fmt.Errorf("credential %s does not belong to this connection", credentialID)
			}
		}
		v := NewVerifier(dialCtx, profileID, m.knownHosts, m.prompter, m.log)
		v.SetOnChanged(func(change domain.HostKeyChange, key ssh.PublicKey) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.connectGen[profileID] == gen {
				m.changedKeys[profileID] = pendingHostKey{change, key}
			}
		})
		cfg, err := clientConfig(dialCtx, profile, cred, v.HostKeyCallback(), authPrompter(m.prompter))
		return cfg, v, err
	}

	m.mu.Lock()
	m.desired[profileID] = true
	m.mu.Unlock()

	gate := newPrerequisiteGate(profile, m.profiles, m.sessions)
	state, security := m.sink(profileID), m.securitySink(profileID)
	hooks := tunnelHooks{
		settings: func() domain.AutoRecoverySettings {
			p, err := m.profiles.Get(profileID)
			if err != nil {
				return domain.DefaultAutoRecovery()
			}
			return p.SSH.AutoRecovery.Normalise()
		},
		wantConnected:   func() bool { return m.wantConnected(profileID) },
		publishRecovery: m.recoverySink(profileID),
		onRecovered: func(forwards []domain.PortForward) {
			_, _ = m.sessions.TransitionWith(profileID, domain.StateConnected, func(s *domain.VPNSession) {
				s.Forwards = forwards
				s.Detail = "reconnected"
				s.TunnelRecovery = nil
			})
		},
		audit: func(event string) { m.log.Info("ssh audit %s profile=%s", event, profile.Name) },
	}
	t, err := open(connectCtx, profile, configFor, m.log, func(s domain.ConnectionState, d string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.connectGen[profileID] == gen {
			state(s, d)
		}
	}, func(s domain.SSHConnectionSecurity) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.connectGen[profileID] == gen {
			security(s)
		}
	}, m.dialConn(profile), gate, hooks)
	if err != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.connectGen[profileID] != gen {
			return domain.VPNSession{ID: sess.ID, Generation: sess.Generation, ProfileID: profileID, State: domain.StateDisconnected}, context.Canceled
		}
		if errors.Is(err, context.Canceled) || connectCtx.Err() != nil {
			return m.cancelled(profileID), fmt.Errorf("the connection attempt was cancelled")
		}
		err = advise(profile, err)
		return m.fail(profile, err), err
	}

	m.mu.Lock()
	if m.connectGen[profileID] != gen || m.tunnels[profileID] != nil {
		m.mu.Unlock()
		t.close()
		return domain.VPNSession{}, context.Canceled
	}
	m.tunnels[profileID] = t
	delete(m.changedKeys, profileID)
	forwards := t.forwards()
	connected, err := m.sessions.TransitionWith(profileID, domain.StateConnected, func(s *domain.VPNSession) {
		s.AssignedIP = domain.LoopbackAddress
		s.Identity = profile.SSH.User + "@" + profile.Host
		s.Interface = "ssh"
		s.Forwards = forwards
	})
	m.mu.Unlock()
	if err != nil {
		m.log.Warn("Tunnel to %s is up but its state could not be recorded: %v", profile.Endpoint(), err)
		connected, _ = m.sessions.Get(profileID)
	}

	if credential.ID != "" {
		if err := m.profiles.RememberCredential(profileID, credential.ID); err != nil {
			m.log.Warn("Could not remember last account for profile=%s: %v", profile.Name, err)
		}
	}

	for _, f := range forwards {
		m.log.Info("Forwarding %s → %s (%s)", f.Local(), f.Remote(), f.Label())
	}
	return connected, nil
}

// Disconnect closes the tunnel and releases its local ports.
func (m *Manager) Disconnect(ctx context.Context, profileID string) (domain.VPNSession, error) {
	profile, err := m.profiles.Get(profileID)
	if err != nil {
		return domain.VPNSession{}, err
	}

	m.mu.Lock()
	m.desired[profileID] = false
	if cancel, ok := m.inflight[profileID]; ok {
		cancel()
		delete(m.inflight, profileID)
	}
	m.connectGen[profileID]++
	t, ok := m.tunnels[profileID]
	delete(m.tunnels, profileID)
	m.mu.Unlock()

	if _, err := m.sessions.Transition(profileID, domain.StateDisconnecting); err != nil {
		m.log.Warn("Disconnect requested for profile=%s in an unexpected state: %v", profile.Name, err)
	}
	if ok {
		t.close()
	}

	final, err := m.sessions.TransitionWith(profileID, domain.StateDisconnected, func(s *domain.VPNSession) {
		s.AssignedIP = ""
		s.Interface = ""
		s.Identity = ""
		s.Forwards = nil
		s.Detail = ""
		s.SSHSecurity = nil
	})
	if err != nil {
		final = domain.VPNSession{ProfileID: profileID, State: domain.StateDisconnected}
	}
	m.log.Info("Closed SSH tunnel profile=%s", profile.Name)
	return final, nil
}

// RefreshStatus reconciles the session table with the tunnels this process
// actually holds.
//
// Unlike a vendor client there is nothing external to read: an SSH tunnel that
// is not in this map does not exist anywhere. So the only correction to make is
// the one that matters after a crash or a stale record — a session claiming to
// be up with no tunnel behind it.
func (m *Manager) RefreshStatus(_ context.Context, profile domain.VPNProfile) {
	if !profile.IsSSHTunnel() {
		return
	}

	m.mu.Lock()
	t, held := m.tunnels[profile.ID]
	if held && t.alive() {
		m.mu.Unlock()
		return
	}
	// A map entry whose supervisor or listener is gone is not a tunnel.
	delete(m.tunnels, profile.ID)
	m.mu.Unlock()
	if held {
		m.log.Warn("SSH tunnel for profile=%s is no longer running; releasing it", profile.Name)
		t.close()
	}

	if current, ok := m.sessions.Get(profile.ID); ok && current.State == domain.StateConnected {
		m.sessions.SyncFromStatus(profile.ID, domain.VPNStatus{
			Known: true,
			State: domain.StateDisconnected,
		})
	}
}

// RefreshAll reconciles every SSH profile.
func (m *Manager) RefreshAll(ctx context.Context) {
	for _, profile := range m.profiles.List() {
		m.RefreshStatus(ctx, profile)
	}
}

// Shutdown closes every tunnel, so the application does not leave listeners
// bound behind a window the user just closed.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.stopped = true
	for id, cancel := range m.inflight {
		cancel()
		m.connectGen[id]++
		delete(m.inflight, id)
	}
	tunnels := m.tunnels
	m.tunnels = make(map[string]*tunnel)
	m.mu.Unlock()

	for profileID, t := range tunnels {
		t.close()
		m.log.Info("Closed SSH tunnel for profile=%s on shutdown", profileID)
	}
}

// sink applies the transitions a supervising tunnel drives.
func (m *Manager) dialConn(profile domain.VPNProfile) dialConnFunc {
	address := profile.Endpoint()
	return func(ctx context.Context) (net.Conn, string, error) {
		if profile.JumpHost == "" {
			dialer := net.Dialer{Timeout: dialTimeout}
			conn, err := dialer.DialContext(ctx, "tcp", address)
			return conn, address, err
		}
		conn, err := m.DialVia(ctx, profile.JumpHost, address)
		return conn, address, err
	}
}

func (m *Manager) securitySink(profileID string) securitySink {
	return func(sec domain.SSHConnectionSecurity) {
		current, ok := m.sessions.Get(profileID)
		if !ok {
			return
		}
		copy := sec
		if copy.MACClientToServer == "" {
			copy.MACClientToServer = implicitMACLabel(copy.CipherClientToServer, "")
		}
		if copy.MACServerToClient == "" {
			copy.MACServerToClient = implicitMACLabel(copy.CipherServerToClient, "")
		}
		_, err := m.sessions.TransitionWith(profileID, current.State, func(s *domain.VPNSession) {
			s.SSHSecurity = &copy
		})
		if err != nil {
			m.log.Warn("Could not record SSH security for profile=%s: %v", profileID, err)
		}
	}
}

func (m *Manager) wantConnected(profileID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.desired[profileID]
}

// RetryTunnelRecovery nudges a paused tunnel supervisor to try again now.
func (m *Manager) RetryTunnelRecovery(profileID string) error {
	m.mu.Lock()
	t := m.tunnels[profileID]
	m.mu.Unlock()
	if t == nil {
		return fmt.Errorf("no SSH tunnel is active for this profile")
	}
	state := m.sessions.State(profileID)
	switch state {
	case domain.StateRecoveryBlocked, domain.StateRecoveryWaiting, domain.StateRecovering, domain.StateDegraded:
	default:
		return fmt.Errorf("recovery is not active")
	}
	t.nudgeRecovery()
	return nil
}

func (m *Manager) recoverySink(profileID string) func(*domain.TunnelRecoveryStatus) {
	return func(status *domain.TunnelRecoveryStatus) {
		current, ok := m.sessions.Get(profileID)
		if !ok {
			return
		}
		var copy *domain.TunnelRecoveryStatus
		if status != nil {
			c := *status
			copy = &c
		}
		_, _ = m.sessions.TransitionWith(profileID, current.State, func(s *domain.VPNSession) {
			s.TunnelRecovery = copy
		})
	}
}

func (m *Manager) sink(profileID string) stateSink {
	return func(state domain.ConnectionState, detail string) {
		_, err := m.sessions.TransitionWith(profileID, state, func(s *domain.VPNSession) {
			if state == domain.StateConnecting {
				s.Error = ""
				if strings.HasPrefix(detail, "Waiting for") {
					s.Detail = detail
				}
			}
			if state == domain.StateConnected {
				s.Detail = ""
				if detail == "reconnected" {
					s.Detail = detail
				}
			}
			if state == domain.StateRecoveryWaiting || state == domain.StateRecovering || state == domain.StateRecoveryBlocked || state == domain.StateDegraded {
				if detail != "" {
					s.Detail = detail
				}
				s.SSHSecurity = nil
			}
		})
		if err != nil {
			m.log.Warn("Ignoring tunnel state %s for profile=%s: %v", state, profileID, err)
			return
		}
		if detail != "" {
			m.log.Info("profile=%s tunnel %s", profileID, detail)
		}
	}
}

func (m *Manager) beginConnect(profileID string, parent context.Context) (context.Context, uint64, func()) {
	connectCtx, cancel := context.WithCancel(parent)
	if previous, ok := m.inflight[profileID]; ok {
		previous()
	}
	m.connectGen[profileID]++
	gen := m.connectGen[profileID]
	m.inflight[profileID] = cancel
	return connectCtx, gen, func() {
		cancel()
		m.mu.Lock()
		if m.connectGen[profileID] == gen {
			delete(m.inflight, profileID)
		}
		m.mu.Unlock()
	}
}

func (m *Manager) connectStillCurrent(profileID string, gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connectGen[profileID] == gen
}

func (m *Manager) cancelled(profileID string) domain.VPNSession {
	current, ok := m.sessions.Get(profileID)
	if ok && current.State == domain.StateDisconnected {
		return current
	}
	if ok && current.State.IsActive() {
		final, err := m.sessions.TransitionWith(profileID, domain.StateDisconnected, func(s *domain.VPNSession) {
			s.AssignedIP = ""
			s.Interface = ""
			s.Identity = ""
			s.Forwards = nil
			s.Error = ""
			s.SSHSecurity = nil
		})
		if err == nil {
			return final
		}
	}
	return domain.VPNSession{ProfileID: profileID, State: domain.StateDisconnected}
}

func (m *Manager) fail(profile domain.VPNProfile, cause error) domain.VPNSession {
	reason := m.log.Redact(cause.Error())
	failed := m.sessions.Fail(profile.ID, reason)
	m.log.Error("SSH tunnel failed profile=%s: %s", profile.Name, reason)
	if m.prompter != nil {
		m.prompter.Notify(domain.EventConnectionFailed, domain.ConnectionFailedEvent{
			SessionID: failed.ID, ProfileID: profile.ID, Reason: reason,
		})
	}
	return failed
}

// advise adds the piece of advice a failed dial usually needs.
//
// A bastion inside a customer's network answers nothing at all until their VPN
// is carrying the route, and the failure on its own — a TCP timeout against a
// private address — says only that nobody answered. A tunnel that already
// records what it sits behind is left alone: the router brought that up first,
// so the address really is unreachable and a hint would only mislead.
func advise(profile domain.VPNProfile, cause error) error {
	if profile.Requires != "" || profile.JumpHost != "" || !dialFailed(cause) {
		return cause
	}
	return fmt.Errorf(`%w — if %s is only reachable from inside the customer's network, connect their `+
		`VPN first and record it under "needs another connection first" on this tunnel`, cause, profile.Host)
}

// dialFailed separates "the address did not answer" from everything that
// happens after the connection is open, such as a rejected password.
func dialFailed(cause error) bool {
	var opErr *net.OpError
	return errors.As(cause, &opErr) && opErr.Op == "dial"
}

func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
