package sshtunnel

import (
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
)

func TestKexForPolicyAutomaticNil(t *testing.T) {
	supported := ssh.SupportedAlgorithms().KeyExchanges
	got, err := kexForPolicy(domain.SSHSecuritySettings{Policy: domain.SSHPolicyAutomatic}, supported)
	if err != nil || got != nil {
		t.Fatalf("automatic: got %v err %v", got, err)
	}
}

func TestKexForPolicyRequireHasPQC(t *testing.T) {
	supported := ssh.SupportedAlgorithms().KeyExchanges
	got, err := kexForPolicy(domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC}, supported)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("expected PQC list")
	}
	if got[0] != domain.KexMLKEM768X25519 {
		t.Fatalf("first = %q", got[0])
	}
}

func TestKexForPolicyRequireNoPQC(t *testing.T) {
	_, err := kexForPolicy(domain.SSHSecuritySettings{Policy: domain.SSHPolicyRequirePQC}, []string{ssh.KeyExchangeCurve25519})
	if !errors.Is(err, ErrLocalNoPQC) {
		t.Fatalf("got %v", err)
	}
}

func TestKexForPolicyPreferOrdersPQCFirst(t *testing.T) {
	supported := ssh.SupportedAlgorithms().KeyExchanges
	got, err := kexForPolicy(domain.SSHSecuritySettings{Policy: domain.SSHPolicyPreferPQC}, supported)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 2 {
		t.Fatal("expected PQC + classical")
	}
	if got[0] != domain.KexMLKEM768X25519 {
		t.Fatalf("first = %q", got[0])
	}
}

func TestKexForPolicyCustomRejectsUnknown(t *testing.T) {
	supported := ssh.SupportedAlgorithms().KeyExchanges
	_, err := kexForPolicy(domain.SSHSecuritySettings{
		Policy:        domain.SSHPolicyCustom,
		KexAlgorithms: []string{"not-a-real-kex-algo"},
	}, supported)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestKexForPolicyCustomRejectsSNTRUP(t *testing.T) {
	supported := ssh.SupportedAlgorithms().KeyExchanges
	_, err := kexForPolicy(domain.SSHSecuritySettings{
		Policy:        domain.SSHPolicyCustom,
		KexAlgorithms: []string{domain.KexSNTRUP761X25519},
	}, supported)
	if err == nil {
		t.Fatal("expected error for sntrup not implemented")
	}
}