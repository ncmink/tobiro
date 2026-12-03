package sshtunnel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"net"
	"os"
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
	if h := AuthMismatchHint("u", []string{"password"}, nil, errors.New("ssh: handshake failed: EOF")); h != "" {
		t.Fatalf("got %q", h)
	}
}

// Server with `AuthenticationMethods publickey,password`.
func startKeyThenPasswordServer(t *testing.T, password string) (addr string, authorizedKey ssh.PublicKey) {
	t.Helper()
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, _ := ssh.NewSignerFromKey(hostPriv)
	clientPub, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	clientSigner, _ := ssh.NewSignerFromKey(clientPriv)
	_ = clientPub
	authorized := clientSigner.PublicKey()

	server := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if string(key.Marshal()) != string(authorized.Marshal()) {
				return nil, errors.New("unknown key")
			}
			// Key accepted; the password is the only remaining step.
			return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
				PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
					if string(p) == password {
						return nil, nil
					}
					return nil, errors.New("bad password")
				},
			}}
		},
	}
	server.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if conn, _, reqs, err := ssh.NewServerConn(c, server); err == nil {
					go ssh.DiscardRequests(reqs)
					_ = conn.Wait()
				}
			}()
		}
	}()
	t.Setenv("TOBIRO_TEST_KEY", "")
	keyPEM := marshalKey(t, clientPriv)
	dir := t.TempDir()
	path := dir + "/id"
	if err := os.WriteFile(path, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOBIRO_TEST_KEY", path)
	return ln.Addr().String(), authorized
}

func marshalKey(t *testing.T, key ed25519.PrivateKey) []byte {
	t.Helper()
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block)
}

func dialKeyPassword(t *testing.T, addr, loginPassword string) error {
	t.Helper()
	cred := domain.Credential{
		AuthMethod:     domain.AuthSSHKeyPassword,
		PrivateKeyPath: os.Getenv("TOBIRO_TEST_KEY"),
		LoginPassword:  loginPassword,
	}
	profile := domain.VPNProfile{SSH: domain.SSHSettings{User: "egpts"}}
	cfg, err := clientConfig(context.Background(), profile, cred, ssh.InsecureIgnoreHostKey(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tun := &tunnel{
		config:  cfg,
		onState: func(domain.ConnectionState, string) {},
		dialConn: func(context.Context) (net.Conn, string, error) {
			c, err := net.Dial("tcp", addr)
			return c, addr, err
		},
	}
	client, err := tun.dial(context.Background(), nil)
	if err == nil {
		_ = client.Close()
	}
	return err
}

func TestKeyPlusPasswordAccountSatisfiesBothFactors(t *testing.T) {
	addr, _ := startKeyThenPasswordServer(t, "s3cret")
	if err := dialKeyPassword(t, addr, "s3cret"); err != nil {
		t.Fatalf("key + password should authenticate: %v", err)
	}
}

func TestKeyOnlyAccountAgainstKeyThenPasswordServerSaysPasswordIsNeeded(t *testing.T) {
	addr, _ := startKeyThenPasswordServer(t, "s3cret")
	cred := domain.Credential{AuthMethod: domain.AuthSSHKey, PrivateKeyPath: os.Getenv("TOBIRO_TEST_KEY")}
	cfg, err := clientConfig(context.Background(), domain.VPNProfile{SSH: domain.SSHSettings{User: "egpts"}}, cred, ssh.InsecureIgnoreHostKey(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tun := &tunnel{
		config:  cfg,
		onState: func(domain.ConnectionState, string) {},
		dialConn: func(context.Context) (net.Conn, string, error) {
			c, err := net.Dial("tcp", addr)
			return c, addr, err
		},
	}
	_, err = tun.dial(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "also requires a password") {
		t.Fatalf("want a key+password explanation, got: %v", err)
	}
}

func TestKeyPlusPasswordWrongPasswordFails(t *testing.T) {
	addr, _ := startKeyThenPasswordServer(t, "s3cret")
	if err := dialKeyPassword(t, addr, "nope"); err == nil {
		t.Fatal("wrong password must fail")
	}
}
