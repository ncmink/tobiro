package sshsession_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/session"
	"tobiro/internal/sshsession"
	"tobiro/internal/sshtunnel/sshtest"
)

type observer struct {
	output   chan domain.SSHTerminalOutput
	closed   chan domain.SSHTerminalClosed
	approval chan domain.SSHAttempt
}

func (o observer) Notify(_ string, p any) {
	switch e := p.(type) {
	case domain.SSHTerminalOutput:
		o.output <- e
	case domain.SSHTerminalClosed:
		o.closed <- e
	}
}
func (o observer) ConfirmHostKey(ctx context.Context, _ domain.HostKeyRequest) (bool, error) {
	o.approval <- domain.SSHAttemptFrom(ctx)
	<-ctx.Done()
	return false, ctx.Err()
}
func fixture(t *testing.T, host string, port int, trust string) (*sshsession.Manager, observer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte(trust), 0600); err != nil {
		t.Fatal(err)
	}
	p := domain.VPNProfile{ID: "p", Kind: domain.KindSSHSession, Host: host, Port: port, SSH: domain.SSHSettings{User: "fixture"}}
	m := sshsession.NewManager(profileSource{p}, account{domain.Credential{ID: "a", ProfileID: "p", AuthMethod: domain.AuthPassword, Secret: "test"}}, session.NewManager(), logging.New())
	o := observer{make(chan domain.SSHTerminalOutput, 8), make(chan domain.SSHTerminalClosed, 8), make(chan domain.SSHAttempt, 1)}
	m.SetKnownHosts(path)
	m.SetPrompter(o)
	m.SetTimeouts(500*time.Millisecond, 200*time.Millisecond)
	t.Cleanup(m.Shutdown)
	return m, o
}
func TestCloseDuringHostApproval(t *testing.T) {
	s, err := sshtest.Start(sshtest.Interactive(""))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, o := fixture(t, s.Host(), s.Port(), "")
	m.SetTimeouts(10*time.Second, time.Second)
	result := make(chan error, 1)
	go func() { _, err := m.Connect(t.Context(), "p", "a"); result <- err }()
	select {
	case a := <-o.approval:
		if _, err := m.CloseAttempt("p", a.SessionID, a.Generation); err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no approval prompt")
	}
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("cancelled host approval succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("disconnect did not interrupt approval")
	}
}
func TestBoundedStartup(t *testing.T) {
	for _, stage := range []string{"banner", "approval", "auth", "pty-req", "shell"} {
		t.Run(stage, func(t *testing.T) {
			var m *sshsession.Manager
			if stage == "banner" {
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer ln.Close()
				go func() {
					c, e := ln.Accept()
					if e == nil {
						defer c.Close()
						b := make([]byte, 128)
						for {
							if _, e = c.Read(b); e != nil {
								return
							}
						}
					}
				}()
				m, _ = fixture(t, "127.0.0.1", ln.Addr().(*net.TCPAddr).Port, "")
			} else {
				s, err := sshtest.Start(sshtest.Interactive(stage))
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				trust := s.KnownHostsLine()
				if stage == "approval" {
					trust = ""
				}
				m, _ = fixture(t, s.Host(), s.Port(), trust)
			}
			done := make(chan error, 1)
			go func() { _, err := m.Connect(t.Context(), "p", "a"); done <- err }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("unexpected success")
				}
			case <-time.After(4 * time.Second):
				t.Fatal("stalled startup")
			}
		})
	}
}
func TestAttemptIsolationAndBackpressure(t *testing.T) {
	s, err := sshtest.Start(sshtest.Interactive(""))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, o := fixture(t, s.Host(), s.Port(), s.KnownHostsLine())
	connect := func() domain.VPNSession {
		t.Helper()
		a, err := m.Connect(t.Context(), "p", "a")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	output := func() domain.SSHTerminalOutput {
		select {
		case e := <-o.output:
			return e
		case <-time.After(time.Second):
			t.Fatal("missing terminal output")
		}
		return domain.SSHTerminalOutput{}
	}
	a := connect()
	ea := output()
	if _, err = m.CloseAttempt("p", a.ID, a.Generation); err != nil {
		t.Fatal(err)
	}
	b := connect()
	eb := output()
	if a.ID == b.ID || a.Generation >= b.Generation || eb.SessionID != b.ID {
		t.Fatal("reused session identity")
	}
	if m.Write("p", a.ID, a.Generation, []byte("x")) == nil || m.Resize("p", a.ID, a.Generation, 80, 24) == nil || m.Ack("p", a.ID, a.Generation, ea.Sequence) == nil {
		t.Fatal("stale operation accepted")
	}
	if _, err = m.CloseAttempt("p", a.ID, a.Generation); err == nil {
		t.Fatal("stale close accepted")
	}
	if err = m.Resize("p", b.ID, b.Generation, 100, 30); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-o.closed:
		if e.SessionID != b.ID {
			t.Fatal("wrong session closed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("unacknowledged output did not expire")
	}
	c := connect()
	m.Shutdown()
	if m.Write("p", c.ID, c.Generation, []byte("x")) == nil {
		t.Fatal("shutdown left session active")
	}
}
