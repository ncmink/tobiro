package sshsession

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/session"
	"tobiro/internal/sshcore"
	"tobiro/internal/sshtunnel"
)

const (
	maxTermChunk = 16 * 1024
)

// JumpClientProvider resolves a connected SSH tunnel used as jump host.
type JumpClientProvider interface {
	JumpSSHClient(jumpID string) (*ssh.Client, error)
}

// Notifier emits UI events (terminal output, failures).
type Notifier interface {
	Notify(event string, payload any)
}

// ProfileReader and CredentialResolver match sshtunnel.Manager dependencies.
type ProfileReader interface {
	Get(id string) (domain.VPNProfile, error)
	List() []domain.VPNProfile
	RememberCredential(profileID, credentialID string) error
}

type CredentialResolver interface {
	Resolve(credentialID string) (domain.Credential, error)
}

// Prompter matches sshtunnel for host keys.
type Prompter interface {
	ConfirmHostKey(ctx context.Context, req domain.HostKeyRequest) (bool, error)
	Notify(event string, payload any)
}

type live struct {
	id        string
	gen       uint64
	done      chan struct{}
	ack       chan struct{}
	pending   uint64
	ioMu      sync.Mutex
	client    *ssh.Client
	pty       *ptyStream
	cancel    context.CancelFunc
	startDone chan struct{}
	pumpDone  chan struct{}
}

// Manager owns interactive SSH sessions.
type Manager struct {
	establish, ioTimeout time.Duration
	stopped              bool
	profiles             ProfileReader
	credentials          CredentialResolver
	sessions             *session.Manager
	log                  *logging.Logger
	prompter             Prompter
	jumps                JumpClientProvider
	knownHosts           string

	mu          sync.Mutex
	live        map[string]*live
	changedKeys map[string]sshtunnel.PendingHostKeyChange
}

func NewManager(profiles ProfileReader, creds CredentialResolver, sessions *session.Manager, log *logging.Logger) *Manager {
	return &Manager{
		establish: 2 * time.Minute, ioTimeout: 30 * time.Second,
		profiles:    profiles,
		credentials: creds,
		sessions:    sessions,
		log:         log,
		live:        make(map[string]*live),
		changedKeys: make(map[string]sshtunnel.PendingHostKeyChange),
	}
}

// SetTimeouts configures the startup budget and stalled-consumer/write limit
// before serving connections. Idle shells do not have a read deadline.
func (m *Manager) SetTimeouts(establish, ioTimeout time.Duration) {
	if establish > 0 {
		m.establish = establish
	}
	if ioTimeout > 0 {
		m.ioTimeout = ioTimeout
	}
}

func (m *Manager) SetPrompter(p Prompter)               { m.prompter = p }
func (m *Manager) SetKnownHosts(path string)            { m.knownHosts = path }
func (m *Manager) SetJumpProvider(p JumpClientProvider) { m.jumps = p }

func (m *Manager) CanDisconnect(context.Context, domain.VPNProfile) bool { return true }

func (m *Manager) Connect(ctx context.Context, profileID, credentialID string) (domain.VPNSession, error) {
	profile, err := m.profiles.Get(profileID)
	if err != nil {
		return domain.VPNSession{}, err
	}
	if !profile.IsSSHSession() {
		return domain.VPNSession{}, fmt.Errorf("connection %q is not an SSH session", profile.Name)
	}
	if err := profile.ReadyToConnect(); err != nil {
		return domain.VPNSession{}, err
	}

	credential := domain.Credential{ProfileID: profileID, AuthMethod: domain.AuthSSHAgent}
	if credentialID != "" {
		credential, err = m.credentials.Resolve(credentialID)
		if err != nil {
			return domain.VPNSession{}, err
		}
	}

	if credential.ProfileID != profileID {
		return domain.VPNSession{}, errors.New("account belongs to another profile")
	}
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return domain.VPNSession{}, errors.New("SSH manager is shutting down")
	}
	s, err := m.sessions.Start(profileID, credential.ID)
	if err != nil {
		m.mu.Unlock()
		return domain.VPNSession{}, err
	}
	ctx, cancel := context.WithTimeout(domain.WithSSHAttempt(ctx, s), m.establish)
	defer cancel()
	l := &live{id: s.ID, gen: s.Generation, cancel: cancel, done: make(chan struct{}), ack: make(chan struct{}, 1), startDone: make(chan struct{})}
	defer close(l.startDone)
	m.live[profileID] = l
	delete(m.changedKeys, profileID)
	m.mu.Unlock()
	fail := func(err error) (domain.VPNSession, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.live[profileID] != l {
			return domain.VPNSession{}, context.Canceled
		}
		delete(m.live, profileID)
		close(l.done)
		return m.fail(profile, err), err
	}

	release := m.log.Protect(credential.Secret)
	defer release()
	releaseLogin := m.log.Protect(credential.LoginPassword)
	defer releaseLogin()

	m.log.Info("Opening SSH session profile=%s endpoint=%s", profile.Name, profile.EndpointDisplay())

	verifier := sshtunnel.NewVerifier(ctx, profileID, m.knownHosts, m.prompter, m.log)
	verifier.SetOnChanged(func(change domain.HostKeyChange, key ssh.PublicKey) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.live[profileID] == l {
			m.changedKeys[profileID] = sshtunnel.PendingHostKeyChange{Change: change, Key: key}
		}
	})
	config, err := sshcore.ClientConfig(ctx, profile, credential, verifier.HostKeyCallback(), authPrompter(m.prompter))
	if err != nil {
		return fail(err)
	}

	onSec := func(sec domain.SSHConnectionSecurity) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.live[profileID] == l {
			m.securitySink(profileID)(sec)
		}
	}
	client, err := dialClient(ctx, profile, config, m.dialConn(profile), onSec)
	if err != nil {
		return fail(err)
	}

	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	pty, err := startPTY(ctx, client, 120, 32)
	if !stop() || ctx.Err() != nil {
		_ = client.Close()
		return fail(ctx.Err())
	}
	if err != nil {
		_ = client.Close()
		return fail(err)
	}

	m.mu.Lock()
	if m.live[profileID] != l {
		m.mu.Unlock()
		_ = client.Close()
		return domain.VPNSession{}, context.Canceled
	}
	l.client, l.pty = client, pty
	l.pumpDone = make(chan struct{})

	connected, err := m.sessions.TransitionWith(profileID, domain.StateConnected, func(s *domain.VPNSession) {
		s.Identity = profile.SSH.User + "@" + profile.Host
	})
	m.mu.Unlock()
	go func() { defer close(l.pumpDone); m.pumpTerminal(profileID, l) }()
	if err != nil {
		m.log.Warn("SSH session up but state not recorded: %v", err)
		connected, _ = m.sessions.Get(profileID)
	}
	if credential.ID != "" {
		_ = m.profiles.RememberCredential(profileID, credential.ID)
	}
	m.log.Info("ssh audit %s profile=%s", sshcore.EventConnectionAuthenticated, profile.Name)
	return connected, nil
}

func (m *Manager) Disconnect(ctx context.Context, profileID string) (domain.VPNSession, error) {
	return m.disconnect(profileID, nil)
}

func (m *Manager) disconnect(profileID string, expected *live) (domain.VPNSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	held, ok := m.live[profileID]
	if expected != nil && held != expected {
		return domain.VPNSession{}, errors.New("stale SSH session")
	}
	if ok {
		delete(m.live, profileID)
		held.cancel()
		close(held.done)
		if held.client != nil {
			_ = held.client.Close()
		}
	}
	final, err := m.sessions.TransitionWith(profileID, domain.StateDisconnected, func(s *domain.VPNSession) {
		s.AssignedIP = ""
		s.Interface = ""
		s.Identity = ""
		s.SSHSecurity = nil
	})
	if err != nil {
		return domain.VPNSession{ProfileID: profileID, State: domain.StateDisconnected}, nil
	}
	m.log.Info("ssh audit %s profile=%s", sshcore.EventConnectionClosed, profileID)
	return final, nil
}

func (m *Manager) RefreshStatus(context.Context, domain.VPNProfile) {}
func (m *Manager) RefreshAll(context.Context)                       {}

func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.stopped = true
	all := make(map[string]*live, len(m.live))
	for id, l := range m.live {
		all[id] = l
	}
	m.mu.Unlock()
	for id, l := range all {
		_, _ = m.disconnect(id, l)
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.ioTimeout)
	defer cancel()
	for _, l := range all {
		select {
		case <-l.startDone:
		case <-ctx.Done():
			m.log.Warn("SSH startup cleanup timed out")
			return
		}
		if l.pumpDone != nil {
			select {
			case <-l.pumpDone:
			case <-ctx.Done():
				m.log.Warn("SSH stream cleanup timed out")
				return
			}
		}
	}
}

func (m *Manager) target(profileID, id string, gen uint64, ready bool) (*live, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.live[profileID]
	if l == nil || l.id != id || l.gen != gen || (ready && l.pty == nil) {
		return nil, errors.New("inactive or stale SSH session")
	}
	return l, nil
}
func (m *Manager) CloseAttempt(profileID, id string, gen uint64) (domain.VPNSession, error) {
	l, err := m.target(profileID, id, gen, false)
	if err != nil {
		return domain.VPNSession{}, err
	}
	return m.disconnect(profileID, l)
}
func (m *Manager) operate(profileID, id string, gen uint64, fn func(*ptyStream) error) error {
	l, err := m.target(profileID, id, gen, true)
	if err != nil {
		return err
	}
	if !l.ioMu.TryLock() {
		return errors.New("terminal input busy")
	}
	defer l.ioMu.Unlock()
	timer := time.AfterFunc(m.ioTimeout, func() { _ = l.client.Close() })
	defer timer.Stop()
	return fn(l.pty)
}
func (m *Manager) Write(profileID, id string, gen uint64, data []byte) error {
	if len(data) > 65536 {
		return errors.New("terminal input too large")
	}
	return m.operate(profileID, id, gen, func(p *ptyStream) error { _, err := p.Write(data); return err })
}
func (m *Manager) Resize(profileID, id string, gen uint64, cols, rows int) error {
	if cols < 1 || rows < 1 || cols > 1000 || rows > 1000 {
		return errors.New("invalid terminal dimensions")
	}
	return m.operate(profileID, id, gen, func(p *ptyStream) error { return p.WindowChange(cols, rows) })
}
func (m *Manager) Ack(profileID, id string, gen, sequence uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.live[profileID]
	if l == nil || l.id != id || l.gen != gen || sequence == 0 || sequence != l.pending {
		return errors.New("stale terminal acknowledgement")
	}
	l.pending = 0
	l.ack <- struct{}{}
	return nil
}
func (m *Manager) pumpTerminal(profileID string, l *live) {
	defer func() {
		if _, err := m.disconnect(profileID, l); err == nil && m.prompter != nil {
			m.prompter.Notify(domain.EventSSHTerminalClosed, domain.SSHTerminalClosed{ProfileID: profileID, SessionID: l.id, Generation: l.gen})
		}
	}()
	buf := make([]byte, maxTermChunk)
	for seq := uint64(1); ; seq++ {
		n, err := l.pty.Read(buf)
		if n > 0 && m.prompter != nil {
			m.mu.Lock()
			if m.live[profileID] != l {
				m.mu.Unlock()
				return
			}
			l.pending = seq
			m.mu.Unlock()
			m.prompter.Notify(domain.EventSSHTerminalOutput, domain.SSHTerminalOutput{ProfileID: profileID, SessionID: l.id, Generation: l.gen, Sequence: seq, Data: base64.StdEncoding.EncodeToString(buf[:n])})
			select {
			case <-l.done:
				return
			case <-l.ack:
			case <-time.After(m.ioTimeout):
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (m *Manager) dialConn(profile domain.VPNProfile) dialConnFunc {
	address := profile.Endpoint()
	return func(ctx context.Context) (net.Conn, string, error) {
		if profile.JumpHost == "" {
			d := net.Dialer{Timeout: sshcore.DialTimeout}
			conn, err := d.DialContext(ctx, "tcp", address)
			return conn, address, err
		}
		if m.jumps == nil {
			return nil, address, fmt.Errorf("jump host %q is not connected", profile.JumpHost)
		}
		client, err := m.jumps.JumpSSHClient(profile.JumpHost)
		if err != nil {
			return nil, address, err
		}
		conn, err := client.DialContext(ctx, "tcp", address)
		return conn, address, err
	}
}

func (m *Manager) securitySink(profileID string) func(domain.SSHConnectionSecurity) {
	return func(sec domain.SSHConnectionSecurity) {
		current, ok := m.sessions.Get(profileID)
		if !ok {
			return
		}
		copy := sec
		if copy.MACClientToServer == "" {
			copy.MACClientToServer = sshcore.ImplicitMACLabel(copy.CipherClientToServer, "")
		}
		if copy.MACServerToClient == "" {
			copy.MACServerToClient = sshcore.ImplicitMACLabel(copy.CipherServerToClient, "")
		}
		_, _ = m.sessions.TransitionWith(profileID, current.State, func(s *domain.VPNSession) {
			s.SSHSecurity = &copy
		})
	}
}

func authPrompter(p Prompter) sshcore.AuthPrompter {
	if p == nil {
		return nil
	}
	ap, ok := p.(sshcore.AuthPrompter)
	if !ok {
		return nil
	}
	return ap
}

func (m *Manager) recordHostKeyChange(change domain.HostKeyChange, key ssh.PublicKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.changedKeys[change.ProfileID] = sshtunnel.PendingHostKeyChange{Change: change, Key: key}
}

func (m *Manager) forgetHostKeyChange(profileID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.changedKeys, profileID)
}

// ChangedHostKey reports a refused key change awaiting review.
func (m *Manager) ChangedHostKey(profileID string) (domain.HostKeyChange, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending, ok := m.changedKeys[profileID]
	return pending.Change, ok
}

// ReplaceHostKey trusts the reviewed fingerprint and updates known_hosts.
func (m *Manager) ReplaceHostKey(profileID, fingerprint, sessionID string, generation uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending, ok := m.changedKeys[profileID]
	if !ok {
		return errors.New("there is no changed host key waiting for review on this connection; connect again to see it")
	}
	if pending.Change.SessionID != sessionID || pending.Change.Generation != generation || strings.TrimSpace(fingerprint) != pending.Change.Fingerprint {
		return errors.New("the fingerprint you reviewed is no longer the one this server presented; connect again and review the new one")
	}
	if err := sshtunnel.ReplaceKnownHost(pending.Change, pending.Key); err != nil {
		return err
	}
	delete(m.changedKeys, profileID)
	m.log.Warn("Replaced the host key for SSH session %s", pending.Change.Host)
	return nil
}

func (m *Manager) fail(profile domain.VPNProfile, cause error) domain.VPNSession {
	reason := m.log.Redact(cause.Error())
	failed := m.sessions.Fail(profile.ID, reason)
	m.log.Error("SSH session failed profile=%s: %s", profile.Name, reason)
	if m.prompter != nil {
		m.prompter.Notify(domain.EventConnectionFailed, domain.ConnectionFailedEvent{
			SessionID: failed.ID, ProfileID: profile.ID, Reason: reason,
		})
	}
	return failed
}
