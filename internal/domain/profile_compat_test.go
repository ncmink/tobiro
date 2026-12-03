package domain

import (
	"encoding/json"
	"testing"
)

// Profiles without kind or security must behave as before SSH/PQC features.
func TestLegacyProfileJSONBackwardCompatible(t *testing.T) {
	raw := `{"id":"legacy-vpn","name":"Corp VPN","provider":"forcepoint","host":"vpn.example.com","port":443}`
	var p VPNProfile
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if p.AccessKind() != KindVPN {
		t.Fatalf("kind = %q, want vpn", p.AccessKind())
	}
	if p.IsSSH() || p.IsSSHSession() {
		t.Fatal("legacy profile must not be SSH")
	}
}

func TestLegacySSHTunnelJSONBackwardCompatible(t *testing.T) {
	raw := `{"id":"t1","name":"Bastion","kind":"ssh","provider":"ssh","host":"10.0.0.5","port":22,"ssh":{"user":"ops"}}`
	var p VPNProfile
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if !p.IsSSHTunnel() {
		t.Fatalf("expected SSH tunnel, kind=%q", p.Kind)
	}
	if p.SSH.Security.Policy != "" && NormalizeSSHSecurityPolicy(p.SSH.Security.Policy) != SSHPolicyAutomatic {
		// empty omitempty → automatic
	}
	sec := p.SSH.Security.Normalise()
	if sec.Policy != SSHPolicyAutomatic {
		t.Fatalf("policy = %q, want automatic", sec.Policy)
	}
}

func TestSSHSessionKindKnown(t *testing.T) {
	in := ProfileInput{
		Name:     "Shell",
		Kind:     KindSSHSession,
		Host:     "10.0.0.5",
		Port:     22,
		Provider: ProviderSSH,
		SSH:      SSHSettings{User: "ops"},
	}
	in = in.Normalise()
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	if !in.Kind.IsSSHSession() {
		t.Fatal("normalized kind should be ssh_session")
	}
}