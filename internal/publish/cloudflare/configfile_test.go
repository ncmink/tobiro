package cloudflare

import (
	"os"
	"path/filepath"
	"testing"

	"tobiro/internal/domain"
)

func TestTunnelConfigPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".cloudflared")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tobiro-tobiro-mcp.yaml")
	if err := os.WriteFile(path, []byte("tunnel: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := TunnelConfigPath(domain.PublishedServiceProfile{
		Name:     "tobiro-mcp",
		TunnelID: "11111111-2222-3333-4444-555555555555",
	})
	if got != path {
		t.Fatalf("got %q want %q", got, path)
	}
}

func TestExplicitTunnelConfigPathWins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	got := TunnelConfigPath(domain.PublishedServiceProfile{
		Name:             "Travois",
		TunnelConfigPath: "~/.cloudflared/tobiro-travosis-mcp.yaml",
	})
	want := filepath.Join(home, ".cloudflared", "tobiro-travosis-mcp.yaml")
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestValidateTunnelConfigPath(t *testing.T) {
	for _, ok := range []string{"~/.cloudflared/a.yaml", "/etc/cloudflared/config.yml", `C:\cf\a.yaml`} {
		if err := domain.ValidateTunnelConfigPath(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"relative.yaml", "~/.cloudflared/a.json", "/tmp/a.yaml\nx"} {
		if err := domain.ValidateTunnelConfigPath(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}
