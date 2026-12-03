package sshtunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/sshcore"
)

// A dependent connection never borrows the jump host's user-facing tunnel.
// x/crypto's channel open waits for the peer's reply with no cancellation
// short of closing the whole transport, so each attempt authenticates its own
// transport per hop and closing it is always safe.
const (
	maxJumpDepth        = 8
	maxJumpEstablishing = 8
	maxJumpTransports   = 32
	jumpCleanupTimeout  = 5 * time.Second
)

var (
	jumpEstablishing = make(chan struct{}, maxJumpEstablishing)
	jumpTransports   = make(chan struct{}, maxJumpTransports)
	jumpPending      atomic.Int64
	jumpWorkers      atomic.Int64
)

// JumpStats counts resources owned by isolated jump chains.
type JumpStats struct {
	Establishing, Transports int
	Pending, Workers         int64
}

func CurrentJumpStats() JumpStats {
	return JumpStats{
		Establishing: len(jumpEstablishing),
		Transports:   len(jumpTransports),
		Pending:      jumpPending.Load(),
		Workers:      jumpWorkers.Load(),
	}
}

// DialVia opens address through an isolated, authenticated transport to the
// jump profile, which must be a connected SSH tunnel. The caller owns the
// returned conn; closing it releases every hop it created.
func (m *Manager) DialVia(ctx context.Context, jumpID, address string) (net.Conn, error) {
	return m.dialVia(ctx, jumpID, address, 0)
}

func (m *Manager) dialVia(ctx context.Context, jumpID, address string, depth int) (net.Conn, error) {
	if depth >= maxJumpDepth {
		return nil, fmt.Errorf("this route passes through more than %d jump hosts", maxJumpDepth)
	}
	jump, err := m.profiles.Get(jumpID)
	if err != nil {
		return nil, fmt.Errorf("jump host is no longer configured: %w", err)
	}
	if !jump.IsSSHTunnel() {
		return nil, fmt.Errorf("jump host %q is not an SSH tunnel", jump.Name)
	}
	live, ok := m.sessions.Get(jumpID)
	if !ok || live.State != domain.StateConnected {
		return nil, fmt.Errorf("jump host %q is not connected; connect it first", jump.Name)
	}
	credential := domain.Credential{ProfileID: jumpID, AuthMethod: domain.AuthSSHAgent}
	if live.CredentialID != "" {
		if credential, err = m.credentials.Resolve(live.CredentialID); err != nil {
			return nil, fmt.Errorf("jump host %q: %w", jump.Name, err)
		}
		if credential.ProfileID != jumpID {
			return nil, fmt.Errorf("jump host %q: account belongs to another connection", jump.Name)
		}
	}

	if depth == 0 {
		select {
		case jumpEstablishing <- struct{}{}:
		default:
			return nil, fmt.Errorf("too many jump connections are being established (limit %d); wait and try again", maxJumpEstablishing)
		}
		defer func() { <-jumpEstablishing }()
	}
	client, done, err := m.ownJump(ctx, jump, credential, depth)
	if err != nil {
		return nil, err
	}
	conn, err := openOwned(ctx, client, address)
	if err == nil {
		if now, ok := m.sessions.Get(jumpID); !ok || now.State != domain.StateConnected || now.Generation != live.Generation {
			_ = conn.Close()
			err = fmt.Errorf("jump host %q disconnected while this connection was being opened", jump.Name)
		}
	}
	if err != nil {
		_ = client.Close()
		waitWorker(done)
		return nil, fmt.Errorf("open %s through jump host %q: %w", address, jump.Name, err)
	}
	return &ownedConn{Conn: conn, client: client, done: done}, nil
}

// ownJump authenticates one transport to jump with that profile's own trust,
// account and key exchange policy. Nothing is inherited from its live tunnel.
func (m *Manager) ownJump(ctx context.Context, jump domain.VPNProfile, credential domain.Credential, depth int) (*ssh.Client, chan struct{}, error) {
	select {
	case jumpTransports <- struct{}{}:
	default:
		return nil, nil, fmt.Errorf("too many isolated jump connections are open (limit %d); disconnect some sessions first", maxJumpTransports)
	}
	release := func() { <-jumpTransports }

	address := jump.Endpoint()
	var conn net.Conn
	var err error
	if jump.JumpHost != "" {
		conn, err = m.dialVia(ctx, jump.JumpHost, address, depth+1)
	} else {
		d := net.Dialer{Timeout: dialTimeout}
		conn, err = d.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("reach jump host %q: %w", jump.Name, err)
	}

	protect := m.log.Protect(credential.Secret)
	defer protect()
	protectLogin := m.log.Protect(credential.LoginPassword)
	defer protectLogin()
	verifier := NewVerifier(ctx, jump.ID, m.knownHosts, m.prompter, m.log)
	config, err := sshcore.ClientConfig(ctx, jump, credential, verifier.HostKeyCallback(), authPrompter(m.prompter))
	if err != nil {
		_ = conn.Close()
		release()
		return nil, nil, fmt.Errorf("jump host %q: %w", jump.Name, err)
	}

	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	sshConn, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if !stop() || ctx.Err() != nil {
		if err == nil {
			_ = sshConn.Close()
		}
		_ = conn.Close()
		release()
		return nil, nil, ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		release()
		return nil, nil, fmt.Errorf("jump host %q: %s", jump.Name, m.log.Redact(err.Error()))
	}
	kex := ""
	if meta, ok := sshConn.(ssh.AlgorithmsConnMetadata); ok {
		kex = meta.Algorithms().KeyExchange
	}
	if err := enforceRequirePQC(jump.SSH.Security.Policy, kex); err != nil {
		_ = sshConn.Close()
		release()
		return nil, nil, fmt.Errorf("jump host %q: %w", jump.Name, err)
	}

	client := ssh.NewClient(sshConn, channels, requests)
	done := make(chan struct{})
	jumpWorkers.Add(1)
	go func() {
		defer close(done)
		defer jumpWorkers.Add(-1)
		defer release()
		_ = client.Wait()
		_ = conn.Close()
	}()
	return client, done, nil
}

// openOwned may abandon the open only by closing client, which this attempt
// owns exclusively.
func openOwned(ctx context.Context, client *ssh.Client, address string) (net.Conn, error) {
	type result struct {
		conn net.Conn
		err  error
	}
	results := make(chan result, 1)
	jumpPending.Add(1)
	jumpWorkers.Add(1)
	go func() {
		conn, err := client.Dial("tcp", address)
		jumpPending.Add(-1)
		jumpWorkers.Add(-1)
		results <- result{conn, err}
	}()
	select {
	case r := <-results:
		if r.err == nil && ctx.Err() != nil {
			_ = r.conn.Close()
			return nil, ctx.Err()
		}
		return r.conn, r.err
	case <-ctx.Done():
		_ = client.Close()
		select {
		case r := <-results:
			if r.conn != nil {
				_ = r.conn.Close()
			}
		case <-time.After(jumpCleanupTimeout):
			return nil, errors.New("jump channel did not stop after its transport closed")
		}
		return nil, ctx.Err()
	}
}

func waitWorker(done chan struct{}) {
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(jumpCleanupTimeout):
	}
}

// ownedConn is the target channel plus the transport it was opened on.
type ownedConn struct {
	net.Conn
	client *ssh.Client
	done   chan struct{}
	once   sync.Once
}

func (c *ownedConn) Close() error {
	c.once.Do(func() {
		_ = c.Conn.Close()
		_ = c.client.Close()
		waitWorker(c.done)
	})
	return nil
}
