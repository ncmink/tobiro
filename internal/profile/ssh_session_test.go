package profile

import (
	"testing"

	"tobiro/internal/domain"
)

// Editing name/group via ProfileInput must not clear SSH server settings on ssh_session
// profiles — the dialog only sends metadata, not the SSH half (same as SSH tunnels).
func TestSSHSessionSurvivesMetadataUpdate(t *testing.T) {
	svc, _ := newService(t)

	created, err := svc.Create(domain.ProfileInput{Name: "PQC lab", Kind: domain.KindSSHSession})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	configured, err := svc.SetTunnel(created.ID, domain.TunnelInput{
		Host: "203.0.113.10",
		Port: 22,
		SSH:  domain.SSHSettings{User: "ubuntu"},
	})
	if err != nil {
		t.Fatalf("set tunnel: %v", err)
	}
	if configured.Host != "203.0.113.10" {
		t.Fatalf("host = %q", configured.Host)
	}

	renamed, err := svc.Update(created.ID, domain.ProfileInput{
		Name: "PQC lab (EC2)",
		Kind: domain.KindSSHSession,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if renamed.Host != "203.0.113.10" || renamed.SSH.User != "ubuntu" {
		t.Fatalf("metadata edit wiped SSH config: %+v", renamed)
	}
	if err := renamed.ReadyToConnect(); err != nil {
		t.Fatalf("ready after update: %v", err)
	}
}

func TestSSHSessionSetTunnelWithoutForwards(t *testing.T) {
	svc, _ := newService(t)
	created, err := svc.Create(domain.ProfileInput{Name: "Session", Kind: domain.KindSSHSession})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := svc.SetTunnel(created.ID, domain.TunnelInput{
		Host: "203.0.113.10",
		Port: 22,
		SSH: domain.SSHSettings{
			User: "ubuntu",
			Security: domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC},
		},
	})
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if len(saved.SSH.Forwards) != 0 {
		t.Fatalf("forwards = %v", saved.SSH.Forwards)
	}
	if err := saved.ReadyToConnect(); err != nil {
		t.Fatalf("ready: %v", err)
	}
}