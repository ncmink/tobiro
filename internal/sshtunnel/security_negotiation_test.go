package sshtunnel

import (
	"context"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/sshtunnel/sshtest"
)

func testClientConfig(t *testing.T, profile domain.VPNProfile) *ssh.ClientConfig {
	t.Helper()
	kex, err := kexForPolicy(profile.SSH.Security, ssh.SupportedAlgorithms().KeyExchanges)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ClientConfig{
		User:            profile.SSH.User,
		Auth:            []ssh.AuthMethod{ssh.Password("test")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         dialTimeout,
	}
	if kex != nil {
		cfg.KeyExchanges = kex
	}
	return cfg
}

func TestNegotiationPQCHybridAutomatic(t *testing.T) {
	server, err := sshtest.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	profile := domain.VPNProfile{
		SSH: domain.SSHSettings{
			User: "u",
			Security: domain.SSHSecuritySettings{Policy: domain.SSHPolicyAutomatic},
		},
	}
	cfg := testClientConfig(t, profile)

	var captured domain.SSHConnectionSecurity
	tun := &tunnel{
		profile: profile,
		config:  cfg,
		onSecurity: func(s domain.SSHConnectionSecurity) {
			captured = s
		},
		dialConn: func(context.Context) (net.Conn, string, error) {
			c, err := net.Dial("tcp", server.Addr())
			return c, server.Addr(), err
		},
	}

	client, err := tun.dial(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if captured.Status != domain.SSHKexPQCHybrid {
		t.Fatalf("status=%q kex=%q", captured.Status, captured.KeyExchange)
	}
	if captured.KeyExchange != domain.KexMLKEM768X25519 {
		t.Fatalf("kex=%q", captured.KeyExchange)
	}
}

func TestNegotiationClassicalOnlyWhenServerRestrictsKex(t *testing.T) {
	server, err := sshtest.Start(sshtest.KeyExchanges(ssh.KeyExchangeCurve25519))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	profile := domain.VPNProfile{
		SSH: domain.SSHSettings{
			User: "u",
			Security: domain.SSHSecuritySettings{Policy: domain.SSHPolicyPreferPQC},
		},
	}
	cfg := testClientConfig(t, profile)

	var captured domain.SSHConnectionSecurity
	tun := &tunnel{
		profile: profile,
		config:  cfg,
		onSecurity: func(s domain.SSHConnectionSecurity) { captured = s },
		dialConn: func(context.Context) (net.Conn, string, error) {
			c, err := net.Dial("tcp", server.Addr())
			return c, server.Addr(), err
		},
	}

	client, err := tun.dial(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if captured.Status != domain.SSHKexClassicalOnly {
		t.Fatalf("status=%q kex=%q", captured.Status, captured.KeyExchange)
	}
}

func TestRequirePQCRejectsClassicalServer(t *testing.T) {
	server, err := sshtest.Start(sshtest.KeyExchanges(ssh.KeyExchangeCurve25519))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	profile := domain.VPNProfile{
		SSH: domain.SSHSettings{
			User: "u",
			Security: domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC},
		},
	}
	cfg := testClientConfig(t, profile)

	tun := &tunnel{
		profile: profile,
		config:  cfg,
		dialConn: func(context.Context) (net.Conn, string, error) {
			c, err := net.Dial("tcp", server.Addr())
			return c, server.Addr(), err
		},
	}

	_, err = tun.dial(context.Background(), nil)
	if err == nil {
		t.Fatal("expected failure")
	}
	if KindOf(err) != FailPolicy {
		t.Fatalf("kind=%q err=%v", KindOf(err), err)
	}
}