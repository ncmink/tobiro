package sshtunnel

import (
	"context"
	"testing"
	"time"

	"tobiro/internal/domain"
)

// Unexpected server drop restores forwards when auto recovery is enabled.
func TestAutoRecoveryAfterServerDrop(t *testing.T) {
	quicken(t)
	r := newRig(t)
	r.trustTheServer(t)
	r.profiles.profile.SSH.AutoRecovery = domain.AutoRecoverySettings{
		Enabled:                  true,
		KeepaliveIntervalSeconds: 5,
		MaxMissedKeepalives:      1,
		InitialRetryDelaySeconds: 1,
		MaxRetryDelaySeconds:     2,
	}
	live, err := r.manager.Connect(context.Background(), "p1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	local := live.Forwards[0].Local()
	states := make(chan domain.ConnectionState, 16)
	r.sessions.AddObserver(func(s domain.VPNSession) { states <- s.State })
	r.server.Drop()
	awaitState(t, states, domain.StateRecovering)
	awaitState(t, states, domain.StateConnected)
	if got := speak(t, local, "after-drop\n"); got != "after-drop\n" {
		t.Fatalf("forward after recovery: %q", got)
	}
}

// Without opt-in, a dead transport ends in failed instead of silently repairing.
func TestAutoRecoveryDisabledStopsOnLoss(t *testing.T) {
	quicken(t)
	r := newRig(t)
	r.trustTheServer(t)
	live, err := r.manager.Connect(context.Background(), "p1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	states := make(chan domain.ConnectionState, 8)
	r.sessions.AddObserver(func(s domain.VPNSession) { states <- s.State })
	r.server.Drop()
	awaitState(t, states, domain.StateFailed)
	if r.sessions.State("p1") != domain.StateFailed {
		t.Fatalf("session state %s", r.sessions.State("p1"))
	}
	_ = live
}

func TestRecoveryDelayGrowsAndCaps(t *testing.T) {
	initial := 5 * time.Second
	max := 60 * time.Second
	d1 := recoveryDelay(initial, max, 1)
	d3 := recoveryDelay(initial, max, 3)
	if d3 <= d1 {
		t.Fatalf("backoff should grow: %v vs %v", d1, d3)
	}
	d10 := recoveryDelay(initial, max, 10)
	if d10 > max {
		t.Fatalf("capped at %v got %v", max, d10)
	}
}