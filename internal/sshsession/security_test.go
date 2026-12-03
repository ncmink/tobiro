package sshsession_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/access"
	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/session"
	"tobiro/internal/sshsession"
	"tobiro/internal/sshtunnel"
	"tobiro/internal/sshtunnel/sshtest"
)

type profileSource struct{ p domain.VPNProfile }

func (s profileSource) Get(string) (domain.VPNProfile, error) { return s.p, nil }
func (s profileSource) List() []domain.VPNProfile             { return []domain.VPNProfile{s.p} }
func (profileSource) RememberCredential(string, string) error { return nil }

type account struct{ c domain.Credential }

func (a account) Resolve(string) (domain.Credential, error) { return a.c, nil }

func checkRequire(t *testing.T, host string, port int, user, trust string, credential domain.Credential, reject bool) {
	checkPolicy(t, host, port, user, trust, credential, reject, domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC}, domain.KexMLKEM768X25519)
}
func checkPolicy(t *testing.T, host string, port int, user, trust string, credential domain.Credential, reject bool, settings domain.SSHSecuritySettings, expected string) {
	t.Helper()
	for _, kind := range []domain.AccessKind{domain.KindSSHSession, domain.KindSSH} {
		t.Run(string(kind), func(t *testing.T) {
			p := domain.VPNProfile{ID: "test", Name: "require-pqc", Kind: kind, Host: host, Port: port,
				SSH: domain.SSHSettings{User: user, Security: settings}}
			credential.ProfileID = p.ID
			states, log := session.NewManager(), logging.New()
			var mgr interface {
				access.Connector
				SetKnownHosts(string)
				Shutdown()
			}
			if kind.IsSSHSession() {
				mgr = sshsession.NewManager(profileSource{p}, account{credential}, states, log)
			} else {
				mgr = sshtunnel.NewManager(profileSource{p}, account{credential}, states, log)
			}
			mgr.SetKnownHosts(trust) // No prompter: unknown or changed hosts cannot be accepted.
			defer mgr.Shutdown()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			s, err := mgr.Connect(ctx, p.ID, credential.ID)
			if reject {
				if err == nil || s.State != domain.StateFailed || s.SSHSecurity == nil || s.SSHSecurity.Status != domain.SSHKexPolicyRejected {
					t.Fatalf("expected a KEX policy rejection, got %v / %+v", err, s.SSHSecurity)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			sec := s.SSHSecurity
			if s.State != domain.StateConnected || sec == nil || sec.Policy != settings.Policy || sec.KeyExchange != expected {
				t.Fatalf("unexpected connection: %s / %+v", s.State, sec)
			}
			if sec.VerifiedHostFingerprint == "" || !sec.ClientAuthenticated {
				t.Fatalf("missing handshake evidence: %+v", sec)
			}
			t.Logf("%s: %s, %s, write=%s read=%s", sec.Policy, sec.KeyExchange, sec.HostKeyAlgorithm, sec.CipherClientToServer, sec.CipherServerToClient)
			if term, ok := mgr.(*sshsession.Manager); ok {
				if err := term.Resize(p.ID, s.ID, s.Generation, 100, 35); err != nil {
					t.Fatal(err)
				}
				if err := term.Write(p.ID, s.ID, s.Generation, []byte("\n")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := mgr.Disconnect(ctx, p.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRequirePQCClassicalFixture(t *testing.T) {
	s, err := sshtest.Start(sshtest.KeyExchanges(ssh.KeyExchangeCurve25519))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	trust := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(trust, []byte(s.KnownHostsLine()), 0600); err != nil {
		t.Fatal(err)
	}
	checkRequire(t, s.Host(), s.Port(), "fixture", trust, domain.Credential{ID: "test", AuthMethod: domain.AuthPassword, Secret: "fixture"}, true)
}
func TestStrictMLKEMFixture(t *testing.T) {
	s, err := sshtest.Start(sshtest.Interactive(""), sshtest.KeyExchanges(domain.KexMLKEM768X25519))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	trust := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(trust, []byte(s.KnownHostsLine()), 0600); err != nil {
		t.Fatal(err)
	}
	c := domain.Credential{ID: "test", AuthMethod: domain.AuthPassword, Secret: "fixture"}
	checkRequire(t, s.Host(), s.Port(), "fixture", trust, c, false)
	checkPolicy(t, s.Host(), s.Port(), "fixture", trust, c, true, domain.SSHSecuritySettings{Policy: domain.SSHPolicyCustom, KexAlgorithms: []string{ssh.KeyExchangeCurve25519}}, ssh.KeyExchangeCurve25519)
}

func TestHostVerificationIsIndependentOfClientAuthentication(t *testing.T) {
	server, err := sshtest.Start(sshtest.RequirePassword("correct"))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	p := domain.VPNProfile{ID: "test", Kind: domain.KindSSHSession, Host: server.Host(), Port: server.Port(),
		SSH: domain.SSHSettings{User: "fixture", Security: domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC}}}
	for _, trusted := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "known_hosts")
		want := ""
		if trusted {
			if err := os.WriteFile(path, []byte(server.KnownHostsLine()), 0600); err != nil {
				t.Fatal(err)
			}
			want = server.Fingerprint()
		}
		m := sshsession.NewManager(profileSource{p}, account{domain.Credential{ID: "test", ProfileID: p.ID,
			AuthMethod: domain.AuthPassword, Secret: "wrong"}}, session.NewManager(), logging.New())
		m.SetKnownHosts(path)
		s, err := m.Connect(t.Context(), p.ID, "test")
		m.Shutdown()
		if err == nil || s.SSHSecurity == nil || s.SSHSecurity.ClientAuthenticated || s.SSHSecurity.VerifiedHostFingerprint != want {
			t.Fatalf("trusted=%v: error=%v security=%+v", trusted, err, s.SSHSecurity)
		}
	}
}

// Opt-in: use only an existing trust record and private key. No saved profile,
// forward, remote command or trust-store mutation is needed.
func TestRequirePQCLab(t *testing.T) {
	addr := os.Getenv("TOBIRO_PQC_ENDPOINT")
	if addr == "" {
		t.Skip("live SSH lab not requested")
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	trust := os.Getenv("TOBIRO_PQC_KNOWN_HOSTS")
	if _, err := os.Stat(trust); err != nil {
		t.Fatal(err)
	}
	for _, p := range []domain.SSHSecuritySettings{{Policy: domain.SSHPolicyRequirePQC}, {Policy: domain.SSHPolicyPreferPQC}, {Policy: domain.SSHPolicyAutomatic}, {Policy: domain.SSHPolicyCustom, KexAlgorithms: []string{domain.KexMLKEM768X25519}}, {Policy: domain.SSHPolicyCustom, KexAlgorithms: []string{ssh.KeyExchangeCurve25519}}} {
		kex := domain.KexMLKEM768X25519
		if len(p.KexAlgorithms) > 0 {
			kex = p.KexAlgorithms[0]
		}
		t.Run(string(p.Policy)+"-"+kex, func(t *testing.T) {
			checkPolicy(t, host, port, os.Getenv("TOBIRO_PQC_USER"), trust,
				domain.Credential{ID: "test", AuthMethod: domain.AuthSSHKey, PrivateKeyPath: os.Getenv("TOBIRO_PQC_KEY")}, false, p, kex)
		})
	}
}
