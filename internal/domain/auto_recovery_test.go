package domain

import "testing"

func TestAutoRecoveryDefaultsDisabled(t *testing.T) {
	if got := DefaultAutoRecovery(); got.Enabled {
		t.Fatal("default must be disabled")
	}
}

func TestAutoRecoveryValidateEnabled(t *testing.T) {
	a := AutoRecoverySettings{Enabled: true, KeepaliveIntervalSeconds: 15, MaxMissedKeepalives: 3, InitialRetryDelaySeconds: 5, MaxRetryDelaySeconds: 60}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAutoRecoveryRejectsInvertedDelays(t *testing.T) {
	a := AutoRecoverySettings{Enabled: true, InitialRetryDelaySeconds: 90, MaxRetryDelaySeconds: 10}
	if err := a.Validate(); err == nil {
		t.Fatal("expected inverted delays to fail")
	}
}