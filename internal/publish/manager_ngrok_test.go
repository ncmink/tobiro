package publish

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	ngrokfake "tobiro/internal/publish/ngrok/fake"
	"tobiro/internal/security"
	"tobiro/internal/store"
)

func TestNgrokLifecycleWithFakeAgent(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/data.json")
	if err != nil {
		t.Fatal(err)
	}
	fs := &persistentFakeStore{inner: security.NewMemoryStore("test")}
	mgr := NewManager(NewProfileService(st), fs, "test", logging.New())
	mgr.SetNgrokAgentFactory(ngrokfake.NewAgentFactory(&ngrokfake.Agent{PublicHost: "fake.ngrok-free.app"}))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var port int
	if _, err := fmt.Sscanf(u.Port(), "%d", &port); err != nil {
		t.Fatal(err)
	}

	ps := NewProfileService(st)
	p, err := ps.Create(domain.PublishedServiceInput{
		Name:          "MCP",
		Provider:      domain.PublishProviderNgrok,
		OriginHost:    "127.0.0.1",
		OriginPort:    port,
		OriginPath:    "/mcp",
		PublicPath:    "/mcp",
		ExposureScope: domain.ExposurePathOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_ = st.Update(func(d *store.Data) error {
		for i := range d.PublishedServices {
			if d.PublishedServices[i].ID == p.ID {
				d.PublishedServices[i].PublicationAcknowledgedAt = &now
				d.PublishedServices[i].ExposureScopeAcknowledgedAt = &now
				d.PublishedServices[i].ConsentConfigRevision = d.PublishedServices[i].ConfigRevision
			}
		}
		return nil
	})
	if err := mgr.SetNgrokAuthtoken("test-token-value"); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr.BindAppContext(ctx)

	if err := mgr.Start(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	view, err := mgr.Status(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Runtime.Process != domain.ProcessRunning {
		t.Fatalf("process=%s err=%s", view.Runtime.Process, view.Runtime.Error)
	}
	if view.Runtime.ConfirmedPublicURL != "https://fake.ngrok-free.app/mcp" {
		t.Fatalf("confirmed=%q", view.Runtime.ConfirmedPublicURL)
	}
	time.Sleep(400 * time.Millisecond)
	view, err = mgr.Status(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Runtime.Process != domain.ProcessRunning {
		t.Fatalf("endpoint dropped after start: process=%s err=%s", view.Runtime.Process, view.Runtime.Error)
	}
	if err := mgr.Stop(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
}

// persistentFakeStore wraps MemoryStore but is not detected as ephemeral.
type persistentFakeStore struct {
	inner *security.MemoryStore
}

func (p *persistentFakeStore) Backend() string           { return p.inner.Backend() }
func (p *persistentFakeStore) Available() (bool, string) { return p.inner.Available() }
func (p *persistentFakeStore) Set(ref string, w security.SecretWrite) error {
	return p.inner.Set(ref, w)
}
func (p *persistentFakeStore) Get(ref string) (string, error) { return p.inner.Get(ref) }
func (p *persistentFakeStore) Has(ref string) bool            { return p.inner.Has(ref) }
func (p *persistentFakeStore) Delete(ref string) error        { return p.inner.Delete(ref) }
