package cloudflare

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFetchConnectorToken(t *testing.T) {
	bin := buildFakeCloudflared(t)
	token, err := FetchConnectorToken(context.Background(), bin, "11111111-2222-3333-4444-555555555555")
	if err != nil {
		t.Fatal(err)
	}
	if token != "eyJhbGciOiJIUzI1NiJ9.fake.token.value" {
		t.Fatalf("token %q", token)
	}
}

func TestFetchConnectorTokenRejectsBadUUID(t *testing.T) {
	bin := buildFakeCloudflared(t)
	if _, err := FetchConnectorToken(context.Background(), bin, "not-a-uuid"); err == nil {
		t.Fatal("expected error")
	}
}

func buildFakeCloudflared(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "cloudflared")
	src := filepath.Join("..", "testsupport", "fakecloudflared")
	out, err := exec.Command("go", "build", "-o", path, src).CombinedOutput()
	if err != nil {
		t.Fatalf("build fake: %v\n%s", err, out)
	}
	return path
}

func TestSanitizeCloudflaredCLI(t *testing.T) {
	raw := "WRN outdated\nfailed: no cert\n"
	if got := sanitizeCloudflaredCLI(raw); got == "" {
		t.Fatal("expected message")
	}
}