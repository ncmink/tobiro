package sshtunnel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
)

// A password-only server must yield an explanation, not x/crypto's bare
// "attempted methods [none], no supported methods remain".
func TestKeyAccountAgainstPasswordOnlyServerExplainsMismatch(t *testing.T) {
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, _ := ssh.NewSignerFromKey(hostPriv)
	server := &ssh.ServerConfig{
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			return nil, errors.New("no")
		},
	}
	server.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_, _, _, _ = ssh.NewServerConn(c, server)
		_ = c.Close()
	}()

	_, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	clientSigner, _ := ssh.NewSignerFromKey(clientPriv)
	tun := &tunnel{
		config: &ssh.ClientConfig{
			User:            "administrator",
			Auth:            []ssh.AuthMethod{ssh.PublicKeys(clientSigner)},
			HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		},
		onState: func(domain.ConnectionState, string) {},
		dialConn: func(context.Context) (net.Conn, string, error) {
			c, err := net.Dial("tcp", ln.Addr().String())
			return c, ln.Addr().String(), err
		},
	}

	_, err = tun.dial(context.Background(), nil)
	if err == nil {
		t.Fatal("expected an auth failure")
	}
	msg := err.Error()
	if !strings.Contains(msg, "does not accept SSH keys") || !strings.Contains(msg, "password") {
		t.Fatalf("unhelpful error: %s", msg)
	}
	if KindOf(err) != FailAuth {
		t.Fatalf("kind = %q, want auth", KindOf(err))
	}
}

func TestAuthMismatchHintIgnoresOtherErrors(t *testing.T) {
	if h := authMismatchHint("u", []string{"password"}, errors.New("ssh: handshake failed: EOF")); h != "" {
		t.Fatalf("got %q", h)
	}
}
