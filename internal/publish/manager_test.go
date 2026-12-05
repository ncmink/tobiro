package publish

import (
	"context"
	"strings"
	"testing"

	"tobiro/internal/logging"
	"tobiro/internal/publish/cloudflare"
	"tobiro/internal/security"
	"tobiro/internal/store"
)

func TestDetectMissingCloudflared(t *testing.T) {
	st, _ := store.Open(t.TempDir() + "/data.json")
	mgr := NewManager(NewProfileService(st), security.NewMemoryStore("test"), "test", logging.New())
	_, err := mgr.DetectCloudflared(context.Background(), "/no/such/cloudflared")
	if err == nil {
		t.Fatal("expected error")
	}
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = cloudflare.ErrNotInstalled
}
