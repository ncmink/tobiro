package cloudflare

import (
	"context"
	"strings"
	"testing"

	"tobiro/internal/domain"
)

func TestRunArgsNeverIncludesRawToken(t *testing.T) {
	profile := domain.PublishedServiceProfile{
		TunnelID:      "11111111-2222-3333-4444-555555555555",
		AuthMode:      domain.TunnelAuthRemotelyManagedToken,
		MetricsListen: "127.0.0.1:45999",
	}
	token := "eyJhbGciOiJIUzI1NiJ9.super-secret-token"
	args, err := RunArgs(context.Background(), profile, "/tmp/tobiro/token.file")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, token) {
		t.Fatalf("args contain token: %v", args)
	}
	if !strings.Contains(joined, "--token-file") {
		t.Fatalf("missing token-file arg: %v", args)
	}
	runAt := indexOf(args, "run")
	metricsAt := indexOf(args, "--metrics")
	if metricsAt < 0 || runAt < 0 || metricsAt > runAt {
		t.Fatalf("--metrics must precede run: %v", args)
	}
}

func indexOf(slice []string, s string) int {
	for i, v := range slice {
		if v == s {
			return i
		}
	}
	return -1
}

func TestRunArgsPassesLoopbackOrigin(t *testing.T) {
	profile := domain.PublishedServiceProfile{
		TunnelID:   "11111111-2222-3333-4444-555555555555",
		AuthMode:   domain.TunnelAuthRemotelyManagedToken,
		OriginHost: "127.0.0.1",
		OriginPort: 17890,
	}
	args, err := RunArgs(context.Background(), profile, "/tmp/tobiro/token.file")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--url http://127.0.0.1:17890") {
		t.Fatalf("missing --url origin: %v", args)
	}
	if args[len(args)-1] != profile.TunnelID {
		t.Fatalf("tunnel id must stay last: %v", args)
	}
}