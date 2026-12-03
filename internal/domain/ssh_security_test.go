package domain

import (
	"encoding/json"
	"testing"
)

func TestSSHSettingsBackwardCompatibleSecurity(t *testing.T) {
	var s SSHSettings
	if err := json.Unmarshal([]byte(`{"user":"u","forwards":[]}`), &s); err != nil {
		t.Fatal(err)
	}
	if NormalizeSSHSecurityPolicy(s.Security.Policy) != SSHPolicyAutomatic {
		t.Fatalf("policy = %q", s.Security.Policy)
	}
}

func TestClassifyKex(t *testing.T) {
	tests := []struct {
		kex  string
		want SSHKexStatus
	}{
		{KexMLKEM768X25519, SSHKexPQCHybrid},
		{KexSNTRUP761X25519, SSHKexPQCHybrid},
		{"curve25519-sha256", SSHKexClassicalOnly},
		{"ecdh-sha2-nistp256", SSHKexClassicalOnly},
		{"weird-kex-v1", SSHKexUnknown},
		{"", SSHKexUnknown},
	}
	for _, tc := range tests {
		if got := ClassifyKex(tc.kex); got != tc.want {
			t.Errorf("ClassifyKex(%q) = %q, want %q", tc.kex, got, tc.want)
		}
	}
}

func TestSSHSecurityCustomValidation(t *testing.T) {
	s := SSHSecuritySettings{Policy: SSHPolicyCustom, KexAlgorithms: []string{"mlkem768x25519-sha256"}}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := SSHSecuritySettings{Policy: SSHPolicyCustom, KexAlgorithms: []string{"BAD NAME"}}
	if bad.Validate() == nil {
		t.Fatal("expected invalid name")
	}
}