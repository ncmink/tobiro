package sshtunnel

import (
	"context"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"tobiro/internal/domain"
	"tobiro/internal/session"
	"tobiro/internal/sshtunnel/sshtest"
)

// A server that never answers channel opens must not turn every accepted
// local socket into another goroutine waiting on the shared transport.
func TestStalledForwardOpensAreBounded(t *testing.T) {
	srv, err := sshtest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	backend := echo(t)
	remote := backend.Addr().(*net.TCPAddr)
	local := freePort(t)

	t.Setenv("SSH_AUTH_SOCK", "")
	trust := t.TempDir() + "/known_hosts"
	if err := os.WriteFile(trust, []byte(srv.KnownHostsLine()), 0o600); err != nil {
		t.Fatal(err)
	}
	profile := domain.VPNProfile{ID: "t", Name: "t", Kind: domain.KindSSH, Provider: domain.ProviderSSH,
		Host: srv.Host(), Port: srv.Port(), SSH: domain.SSHSettings{User: "u",
			Forwards: []domain.PortForward{{Name: "f", LocalPort: local, RemoteHost: "127.0.0.1", RemotePort: remote.Port}}}}
	store := &mapProfiles{all: map[string]domain.VPNProfile{"t": profile}}
	creds := routeCreds{"c": {ID: "c", ProfileID: "t", AuthMethod: domain.AuthPassword, Secret: "pw"}}
	manager := NewManager(store, creds, session.NewManager(), testLogger())
	manager.SetKnownHosts(trust)
	t.Cleanup(manager.Shutdown)
	if _, err := manager.Connect(context.Background(), "t", "c"); err != nil {
		t.Fatal(err)
	}

	srv.StallForwardsTo(net.JoinHostPort("127.0.0.1", strconv.Itoa(remote.Port)))
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(local))
	var held []net.Conn
	t.Cleanup(func() {
		for _, c := range held {
			_ = c.Close()
		}
	})
	for i := 0; i < maxPendingForwardOpens; i++ {
		c, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		select {
		case <-srv.StalledOpens():
		case <-time.After(5 * time.Second):
			t.Fatalf("open %d never reached the server", i)
		}
	}

	extra, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer extra.Close()
	_ = extra.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := extra.Read(make([]byte, 1)); err == nil || isTimeout(err) {
		t.Fatalf("an open beyond the bound was not refused: %v", err)
	}
	select {
	case <-srv.StalledOpens():
		t.Fatal("an open beyond the bound reached the server")
	default:
	}
}

func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}
