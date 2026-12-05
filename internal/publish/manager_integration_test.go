package publish

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/security"
	"tobiro/internal/store"
)

func TestPublicationLifecycleWithFakeCloudflared(t *testing.T) {
	t.Setenv("TOBIRO_TUNNEL_TOKEN_DIR", t.TempDir())
	fake := buildFakeCloudflared(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	st, err := store.Open(t.TempDir() + "/data.json")
	if err != nil {
		t.Fatal(err)
	}
	ps := NewProfileService(st)
	mgr := NewManager(ps, security.NewMemoryStore("test"), "test", logging.New())
	if err := mgr.Recover(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr.BindAppContext(ctx)

	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	var port int
	if _, err := fmt.Sscanf(portStr, "%d", &port); err != nil {
		t.Fatal(err)
	}

	p, err := ps.Create(domain.PublishedServiceInput{
		Name:            "Test MCP",
		TunnelID:        "11111111-2222-3333-4444-555555555555",
		OriginHost:      host,
		OriginPort:      port,
		OriginPath:      "/mcp",
		PublicHostname:  "example.com",
		MetricsListen:   "127.0.0.1:45999",
		CloudflaredPath: fake,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_ = st.Update(func(d *store.Data) error {
		for i := range d.PublishedServices {
			if d.PublishedServices[i].ID == p.ID {
				d.PublishedServices[i].PublicationAcknowledgedAt = &now
				d.PublishedServices[i].TunnelRoutesAcknowledgedAt = &now
				d.PublishedServices[i].ConsentConfigRevision = d.PublishedServices[i].ConfigRevision
			}
		}
		return nil
	})
	if err := mgr.SetTunnelToken(p.ID, "eyJhbGciOiJIUzI1NiJ9.fake.token.value"); err != nil {
		t.Fatal(err)
	}

	if err := mgr.Start(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Start(ctx, p.ID); err == nil {
		t.Fatal("duplicate start should fail")
	}

	time.Sleep(600 * time.Millisecond)
	view, err := mgr.Status(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Runtime.Process != domain.ProcessRunning {
		t.Fatalf("process = %s", view.Runtime.Process)
	}
	if view.Runtime.Origin != domain.OriginAvailable {
		t.Fatalf("origin = %s detail=%s", view.Runtime.Origin, view.Runtime.Detail)
	}
	for _, line := range view.LogTail {
		if strings.Contains(line, "eyJhbGci") {
			t.Fatalf("token leaked in logs: %s", line)
		}
	}

	if err := mgr.Stop(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	view, _ = mgr.Status(p.ID)
	if view.Runtime.Process != domain.ProcessStopped {
		t.Fatalf("after stop process = %s", view.Runtime.Process)
	}
	if view.Runtime.Tunnel != domain.TunnelDisconnected {
		t.Fatalf("after stop tunnel = %s", view.Runtime.Tunnel)
	}

	mgr.Shutdown()
}
