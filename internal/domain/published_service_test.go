package domain

import (
	"strings"
	"testing"
)

func TestPublishedServiceInputRejectsNonLoopbackOrigin(t *testing.T) {
	in := PublishedServiceInput{
		Name:           "Kube MCP",
		TunnelID:       "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		OriginHost:     "192.168.1.10",
		OriginPort:     17890,
		PublicHostname: "kube.example.com",
	}
	if err := in.Validate(); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("Validate() = %v, want loopback rejection", err)
	}
}

func TestPublishedServiceInputRejectsCredentialsInPublicHost(t *testing.T) {
	in := PublishedServiceInput{
		Name:           "Bad",
		TunnelID:       "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		OriginPort:     8080,
		PublicHostname: "user:pass@evil.example.com",
	}
	if err := in.Validate(); err == nil {
		t.Fatal("expected error for credentials in hostname")
	}
}

func TestDefaultMetricsListenIsLoopback(t *testing.T) {
	addr := DefaultMetricsListen("svc_test")
	if err := validateLoopbackMetrics(addr); err != nil {
		t.Fatalf("DefaultMetricsListen: %v", err)
	}
}