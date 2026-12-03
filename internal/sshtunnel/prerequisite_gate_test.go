package sshtunnel

import (
	"testing"

	"tobiro/internal/domain"
	"tobiro/internal/session"
)

func TestPrerequisiteGateBlocksMissingVPN(t *testing.T) {
	sessions := session.NewManager()
	profiles := &mapProfiles{all: map[string]domain.VPNProfile{
		"vpn": {ID: "vpn", Name: "Tailscale path", Kind: domain.KindVPN},
		"t":   {ID: "t", Name: "tunnel", Requires: "vpn"},
	}}
	g := newPrerequisiteGate(profiles.all["t"], profiles, sessions)
	block, detail := g.evaluate()
	if !block || detail == "" {
		t.Fatalf("expected block, got block=%v detail=%q", block, detail)
	}
}