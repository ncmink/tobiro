package sshtunnel

import (
	"context"
	"testing"
	"time"

	"tobiro/internal/domain"
	"tobiro/internal/sshtunnel/sshtest"
)

func TestSSHSecurityRecordedAndCleared(t *testing.T) {
	r := newRig(t)
	r.trustTheServer(t)

	_, err := r.manager.Connect(context.Background(), "p1", "c1")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	deadline := time.After(2 * time.Second)
	for {
		current, ok := r.sessions.Get("p1")
		if ok && current.SSHSecurity != nil && current.SSHSecurity.Status == domain.SSHKexPQCHybrid {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("session ssh security = %+v", current)
		case <-time.After(20 * time.Millisecond):
		}
	}

	if _, err := r.manager.Disconnect(context.Background(), "p1"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	current, ok := r.sessions.Get("p1")
	if !ok {
		t.Fatal("session missing after disconnect")
	}
	if current.SSHSecurity != nil {
		t.Fatalf("expected ssh security cleared, got %+v", current.SSHSecurity)
	}
}

func TestRequirePQCFailedKeepsSecuritySnapshot(t *testing.T) {
	r := newRig(t, sshtest.KeyExchanges(sshKeyExchangeCurve25519Only()...))
	r.trustTheServer(t)
	r.profiles.profile.SSH.Security = domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC}

	_, err := r.manager.Connect(context.Background(), "p1", "c1")
	if err == nil {
		t.Fatal("expected require PQC to fail against classical-only server")
	}

	current, ok := r.sessions.Get("p1")
	if !ok || current.State != domain.StateFailed {
		t.Fatalf("session = %+v, want failed", current)
	}
	if current.SSHSecurity == nil || current.SSHSecurity.Status != domain.SSHKexPolicyRejected {
		t.Fatalf("ssh security = %+v, want policy_rejected", current.SSHSecurity)
	}
}

func sshKeyExchangeCurve25519Only() []string {
	return []string{"curve25519-sha256", "curve25519-sha256@libssh.org"}
}