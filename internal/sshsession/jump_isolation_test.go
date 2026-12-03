package sshsession_test

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/session"
	"tobiro/internal/sshsession"
	"tobiro/internal/sshtunnel"
	"tobiro/internal/sshtunnel/sshtest"
)

type routes struct {
	mu sync.Mutex
	p  map[string]domain.VPNProfile
}

func (r *routes) Get(id string) (domain.VPNProfile, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.p[id]
	if !ok {
		return domain.VPNProfile{}, errors.New("no such profile")
	}
	return p, nil
}
func (r *routes) List() []domain.VPNProfile {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.VPNProfile, 0, len(r.p))
	for _, p := range r.p {
		out = append(out, p)
	}
	return out
}
func (r *routes) RememberCredential(_, _ string) error { return nil }
func (r *routes) set(p domain.VPNProfile) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.p[p.ID] = p
}

type accounts struct {
	mu sync.Mutex
	c  map[string]domain.Credential
}

func (a *accounts) Resolve(id string) (domain.Credential, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.c[id]
	if !ok {
		return domain.Credential{}, errors.New("no such account")
	}
	return c, nil
}
func (a *accounts) set(c domain.Credential) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.c[c.ID] = c
}

// acker keeps established terminals alive by acknowledging every frame.
type acker struct{ m *sshsession.Manager }

func (a *acker) Notify(_ string, p any) {
	if e, ok := p.(domain.SSHTerminalOutput); ok {
		go func() { _ = a.m.Ack(e.ProfileID, e.SessionID, e.Generation, e.Sequence) }()
	}
}
func (a *acker) ConfirmHostKey(context.Context, domain.HostKeyRequest) (bool, error) {
	return false, errors.New("unexpected host key prompt")
}

type chain struct {
	t        *testing.T
	routes   *routes
	accounts *accounts
	sessions *session.Manager
	tunnels  *sshtunnel.Manager
	ssh      *sshsession.Manager
	log      *logging.Logger
	trust    string
}

func newChain(t *testing.T, servers ...*sshtest.Server) *chain {
	t.Helper()
	t.Setenv("SSH_AUTH_SOCK", "")
	c := &chain{
		t:        t,
		routes:   &routes{p: map[string]domain.VPNProfile{}},
		accounts: &accounts{c: map[string]domain.Credential{}},
		sessions: session.NewManager(),
		log:      logging.New(),
		trust:    filepath.Join(t.TempDir(), "known_hosts"),
	}
	c.writeTrust(servers...)
	c.tunnels = sshtunnel.NewManager(c.routes, c.accounts, c.sessions, c.log)
	c.tunnels.SetKnownHosts(c.trust)
	c.ssh = sshsession.NewManager(c.routes, c.accounts, c.sessions, c.log)
	c.ssh.SetKnownHosts(c.trust)
	c.ssh.SetPrompter(&acker{c.ssh})
	c.ssh.SetJumpProvider(c.tunnels)
	c.ssh.SetTimeouts(10*time.Second, 10*time.Second)
	t.Cleanup(c.tunnels.Shutdown)
	t.Cleanup(c.ssh.Shutdown)
	return c
}

func (c *chain) writeTrust(servers ...*sshtest.Server) {
	var b strings.Builder
	for _, s := range servers {
		b.WriteString(s.KnownHostsLine())
	}
	if err := os.WriteFile(c.trust, []byte(b.String()), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func secretFor(id string) string { return "pw-" + id + "-do-not-log" }

func (c *chain) tunnel(id string, s *sshtest.Server, jump string, forwards ...domain.PortForward) {
	c.routes.set(domain.VPNProfile{ID: id, Name: id, Kind: domain.KindSSH, Provider: domain.ProviderSSH,
		Host: s.Host(), Port: s.Port(), JumpHost: jump,
		SSH: domain.SSHSettings{User: "u-" + id, Forwards: forwards}})
	c.accounts.set(domain.Credential{ID: "c-" + id, ProfileID: id, Username: "u-" + id, AuthMethod: domain.AuthPassword, Secret: secretFor(id)})
	if _, err := c.tunnels.Connect(context.Background(), id, "c-"+id); err != nil {
		c.t.Fatalf("connect tunnel %s: %v", id, err)
	}
}

func (c *chain) terminal(id, host string, port int, jump string) {
	c.routes.set(domain.VPNProfile{ID: id, Name: id, Kind: domain.KindSSHSession, Host: host, Port: port, JumpHost: jump,
		SSH: domain.SSHSettings{User: "u-" + id}})
	c.accounts.set(domain.Credential{ID: "c-" + id, ProfileID: id, AuthMethod: domain.AuthPassword, Secret: secretFor(id)})
}

func (c *chain) connect(ctx context.Context, id string) error {
	_, err := c.ssh.Connect(ctx, id, "c-"+id)
	return err
}

// cancelWhen starts a connect of id and cancels it once stalled reports that
// the attempt reached the stage under test.
func (c *chain) cancelWhen(id string, stalled <-chan struct{}) error {
	c.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.connect(ctx, id) }()
	select {
	case <-stalled:
	case err := <-result:
		c.t.Fatalf("%s finished before stalling: %v", id, err)
	case <-time.After(5 * time.Second):
		c.t.Fatalf("%s never reached the stalled stage", id)
	}
	cancel()
	select {
	case err := <-result:
		if err == nil {
			c.t.Fatalf("cancelled %s connected", id)
		}
		return err
	case <-time.After(sshtunnelCleanupBound):
		c.t.Fatalf("cancelling %s did not return", id)
	}
	return nil
}

const sshtunnelCleanupBound = 6 * time.Second

func (c *chain) alive(id string) {
	c.t.Helper()
	s, ok := c.sessions.Get(id)
	if !ok || s.State != domain.StateConnected {
		c.t.Fatalf("%s is no longer connected: %+v", id, s)
	}
	if p, _ := c.routes.Get(id); !p.IsSSHSession() {
		return
	}
	if err := c.ssh.Write(id, s.ID, s.Generation, []byte("echo ok\n")); err != nil {
		c.t.Fatalf("write to %s: %v", id, err)
	}
	if err := c.ssh.Resize(id, s.ID, s.Generation, 100, 30); err != nil {
		c.t.Fatalf("resize %s: %v", id, err)
	}
}

func (c *chain) leakFree() {
	c.t.Helper()
	for _, e := range c.log.Entries() {
		for _, id := range []string{"jump", "a", "b", "other", "hop1", "hop2", "target"} {
			if strings.Contains(e.Message, secretFor(id)) {
				c.t.Fatalf("log leaked a password: %q", e.Message)
			}
		}
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func start(t *testing.T, opts ...sshtest.Option) *sshtest.Server {
	t.Helper()
	s, err := sshtest.Start(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func echoBackend(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func forwardTo(t *testing.T, name string) (domain.PortForward, int) {
	local := freeLocalPort(t)
	return domain.PortForward{Name: name, LocalPort: local, RemoteHost: "127.0.0.1", RemotePort: echoBackend(t)}, local
}

func roundTrip(t *testing.T, port int) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 2*time.Second)
	if err != nil {
		t.Fatalf("tunnel forward %d: %v", port, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("ping\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping\n" {
		t.Fatalf("tunnel forward %d answered %q: %v", port, buf, err)
	}
}

// A stalled direct-tcpip open on the jump host must be cancellable without
// touching the user's jump tunnel, a sibling session through the same jump,
// or an unrelated tunnel; and every cycle must return to the same counts.
func TestStalledJumpCancellationIsIsolated(t *testing.T) {
	jump := start(t)
	other := start(t)
	targetA := start(t, sshtest.Interactive(""))
	targetB := start(t, sshtest.Interactive(""))
	c := newChain(t, jump, other, targetA, targetB)

	jumpForward, jumpLocal := forwardTo(t, "via-jump")
	c.tunnel("jump", jump, "", jumpForward)
	otherForward, otherLocal := forwardTo(t, "unrelated")
	c.tunnel("other", other, "", otherForward)
	c.terminal("a", targetA.Host(), targetA.Port(), "jump")
	c.terminal("b", targetB.Host(), targetB.Port(), "jump")

	if err := c.connect(context.Background(), "b"); err != nil {
		t.Fatalf("session b: %v", err)
	}
	baseline := sshtunnel.CurrentJumpStats()
	if baseline.Transports != 1 || baseline.Pending != 0 || baseline.Establishing != 0 {
		t.Fatalf("one established session should own exactly one jump transport: %+v", baseline)
	}
	jumpConns := jump.Connections()

	jump.StallForwardsTo(net.JoinHostPort(targetA.Host(), strconv.Itoa(targetA.Port())))
	for cycle := 0; cycle < 5; cycle++ {
		if err := c.cancelWhen("a", jump.StalledOpens()); !errors.Is(err, context.Canceled) {
			t.Fatalf("cycle %d: cancelled attempt reported %v", cycle, err)
		}
		if got := sshtunnel.CurrentJumpStats(); got != baseline {
			t.Fatalf("cycle %d: jump resources %+v, want baseline %+v", cycle, got, baseline)
		}
		eventually(t, "the jump host to drop the cancelled transport", func() bool { return jump.Connections() == jumpConns })
		if s, _ := c.sessions.Get("a"); s.State == domain.StateConnected {
			t.Fatalf("cycle %d: cancelled session shows connected", cycle)
		}

		c.alive("jump")
		c.alive("other")
		c.alive("b")
		roundTrip(t, jumpLocal)
		roundTrip(t, otherLocal)
	}

	if _, err := c.ssh.Disconnect(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	if got := sshtunnel.CurrentJumpStats(); got != (sshtunnel.JumpStats{}) {
		t.Fatalf("disconnecting the last session left jump resources: %+v", got)
	}
	c.alive("jump")
	roundTrip(t, jumpLocal)
	c.leakFree()
}

// VPN → hop1 → hop2 → target: a stall at each stage is cancelled and every
// owned hop is released without disconnecting hop1 or hop2's tunnels.
func TestMultiHopStallsAreCancelled(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, hop1, hop2 *sshtest.Server, target string) <-chan struct{}
	}{
		{"first jump", func(_ *testing.T, hop1, hop2 *sshtest.Server, _ string) <-chan struct{} {
			hop1.StallForwardsTo(net.JoinHostPort(hop2.Host(), strconv.Itoa(hop2.Port())))
			return hop1.StalledOpens()
		}},
		{"intermediate jump", func(_ *testing.T, _, hop2 *sshtest.Server, target string) <-chan struct{} {
			hop2.StallForwardsTo(target)
			return hop2.StalledOpens()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hop1 := start(t)
			hop2 := start(t)
			target := start(t, sshtest.Interactive(""))
			c := newChain(t, hop1, hop2, target)
			forward, local := forwardTo(t, "hop2-forward")
			c.tunnel("hop1", hop1, "")
			c.tunnel("hop2", hop2, "hop1", forward)
			c.terminal("target", target.Host(), target.Port(), "hop2")

			baseline := sshtunnel.CurrentJumpStats()
			conns1, conns2 := hop1.Connections(), hop2.Connections()
			stalled := tc.setup(t, hop1, hop2, net.JoinHostPort(target.Host(), strconv.Itoa(target.Port())))
			for cycle := 0; cycle < 3; cycle++ {
				c.cancelWhen("target", stalled)
				if got := sshtunnel.CurrentJumpStats(); got != baseline {
					t.Fatalf("cycle %d: jump resources %+v, want %+v", cycle, got, baseline)
				}
				eventually(t, "hop1 back to baseline", func() bool { return hop1.Connections() == conns1 })
				eventually(t, "hop2 back to baseline", func() bool { return hop2.Connections() == conns2 })
				c.alive("hop1")
				c.alive("hop2")
				roundTrip(t, local)
			}
			c.leakFree()
		})
	}

	t.Run("target handshake", func(t *testing.T) {
		hop1 := start(t)
		hop2 := start(t)
		silent, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer silent.Close()
		accepted := make(chan struct{}, 8)
		go func() {
			for {
				conn, err := silent.Accept()
				if err != nil {
					return
				}
				accepted <- struct{}{}
				go func() { defer conn.Close(); _, _ = io.Copy(io.Discard, conn) }()
			}
		}()
		c := newChain(t, hop1, hop2)
		c.tunnel("hop1", hop1, "")
		c.tunnel("hop2", hop2, "hop1")
		c.terminal("target", "127.0.0.1", silent.Addr().(*net.TCPAddr).Port, "hop2")

		baseline := sshtunnel.CurrentJumpStats()
		conns1, conns2 := hop1.Connections(), hop2.Connections()
		for cycle := 0; cycle < 3; cycle++ {
			c.cancelWhen("target", accepted)
			if got := sshtunnel.CurrentJumpStats(); got != baseline {
				t.Fatalf("cycle %d: jump resources %+v, want %+v", cycle, got, baseline)
			}
			eventually(t, "hop1 back to baseline", func() bool { return hop1.Connections() == conns1 })
			eventually(t, "hop2 back to baseline", func() bool { return hop2.Connections() == conns2 })
			c.alive("hop1")
			c.alive("hop2")
		}
	})
}

// Every isolated hop verifies and negotiates on its own: nothing is inherited
// from the jump host's already-connected tunnel.
func TestIsolatedJumpEnforcesPerHopSecurity(t *testing.T) {
	t.Run("host key mismatch", func(t *testing.T) {
		jump := start(t)
		target := start(t, sshtest.Interactive(""))
		impostor := start(t)
		c := newChain(t, jump, target)
		c.tunnel("jump", jump, "")
		c.terminal("target", target.Host(), target.Port(), "jump")

		line := strings.Replace(impostor.KnownHostsLine(), "]:"+strconv.Itoa(impostor.Port())+" ", "]:"+strconv.Itoa(jump.Port())+" ", 1)
		if line == impostor.KnownHostsLine() {
			t.Fatalf("could not retarget %q", line)
		}
		if err := os.WriteFile(c.trust, []byte(line+target.KnownHostsLine()), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := c.connect(context.Background(), "target"); err == nil {
			t.Fatal("a jump host whose key changed was used")
		}
		if got := sshtunnel.CurrentJumpStats(); got != (sshtunnel.JumpStats{}) {
			t.Fatalf("rejected hop left resources: %+v", got)
		}
		c.alive("jump")
		c.leakFree()
	})

	t.Run("require PQC on a classical jump", func(t *testing.T) {
		jump := start(t, sshtest.KeyExchanges(ssh.KeyExchangeCurve25519))
		target := start(t, sshtest.Interactive(""))
		c := newChain(t, jump, target)
		c.tunnel("jump", jump, "")
		c.terminal("target", target.Host(), target.Port(), "jump")

		p, _ := c.routes.Get("jump")
		p.SSH.Security = domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC}
		c.routes.set(p)
		if err := c.connect(context.Background(), "target"); err == nil {
			t.Fatal("Require PQC jump fell back to a classical key exchange")
		}
		if jump.ForwardCount() != 0 {
			t.Fatal("the target was reached through a hop that failed policy")
		}
		if got := sshtunnel.CurrentJumpStats(); got != (sshtunnel.JumpStats{}) {
			t.Fatalf("rejected hop left resources: %+v", got)
		}
		c.alive("jump")
	})

	t.Run("jump account isolation", func(t *testing.T) {
		jump := start(t)
		target := start(t, sshtest.Interactive(""))
		c := newChain(t, jump, target)
		c.tunnel("jump", jump, "")
		c.terminal("target", target.Host(), target.Port(), "jump")

		c.accounts.set(domain.Credential{ID: "c-jump", ProfileID: "target", AuthMethod: domain.AuthPassword, Secret: secretFor("target")})
		err := c.connect(context.Background(), "target")
		if err == nil || !strings.Contains(err.Error(), "another connection") {
			t.Fatalf("a credential owned by another profile was used for the jump: %v", err)
		}
		if jump.ForwardCount() != 0 {
			t.Fatal("the jump host was used with a foreign account")
		}
	})

	t.Run("disconnected jump is not bypassed", func(t *testing.T) {
		jump := start(t)
		target := start(t, sshtest.Interactive(""))
		c := newChain(t, jump, target)
		c.tunnel("jump", jump, "")
		c.terminal("target", target.Host(), target.Port(), "jump")
		if _, err := c.tunnels.Disconnect(context.Background(), "jump"); err != nil {
			t.Fatal(err)
		}
		if err := c.connect(context.Background(), "target"); err == nil || !strings.Contains(err.Error(), "not connected") {
			t.Fatalf("session connected without its required jump: %v", err)
		}
	})

	t.Run("depth limit", func(t *testing.T) {
		jump := start(t)
		c := newChain(t, jump)
		c.tunnel("hop0", jump, "")
		for i := 1; i <= 9; i++ {
			c.routes.set(domain.VPNProfile{ID: "hop" + strconv.Itoa(i), Name: "hop" + strconv.Itoa(i), Kind: domain.KindSSH,
				Provider: domain.ProviderSSH, Host: jump.Host(), Port: jump.Port(), JumpHost: "hop" + strconv.Itoa(i-1),
				SSH: domain.SSHSettings{User: "u"}})
			if _, err := c.sessions.Start("hop"+strconv.Itoa(i), ""); err != nil {
				t.Fatal(err)
			}
			if _, err := c.sessions.Transition("hop"+strconv.Itoa(i), domain.StateConnected); err != nil {
				t.Fatal(err)
			}
		}
		_, err := c.tunnels.DialVia(context.Background(), "hop9", "127.0.0.1:1")
		if err == nil || !strings.Contains(err.Error(), "more than") {
			t.Fatalf("an over-deep chain was not refused: %v", err)
		}
		if got := sshtunnel.CurrentJumpStats(); got != (sshtunnel.JumpStats{}) {
			t.Fatalf("refused chain left resources: %+v", got)
		}
	})
}
