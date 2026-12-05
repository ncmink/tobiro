package publish

import (
	"testing"
	"time"

	"tobiro/internal/domain"
	"tobiro/internal/store"
)

func TestUpdateDoesNotDeadlock(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/data.json")
	if err != nil {
		t.Fatal(err)
	}
	ps := NewProfileService(st)
	in := domain.PublishedServiceInput{
		Name:           "Travois",
		TunnelID:       "7cdd65a9-9253-4969-8a29-363364ab93e5",
		OriginPort:     8788,
		PublicHostname: "travosis-mcp.biebie.net",
	}
	p, err := ps.Create(in)
	if err != nil {
		t.Fatal(err)
	}
	other := in
	other.Name = "Other"
	other.TunnelID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	other.PublicHostname = "other.example.com"
	if _, err := ps.Create(other); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		in.PublicPath = "/mcp"
		_, err := ps.Update(p.ID, in)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Update hung: uniqueness checks must not re-lock the store")
	}

	in.Name = "other"
	if _, err := ps.Update(p.ID, in); err == nil {
		t.Fatal("expected duplicate name error on update")
	}
}

func TestDuplicateTunnelIDRejected(t *testing.T) {
	st, err := store.Open(t.TempDir() + "/data.json")
	if err != nil {
		t.Fatal(err)
	}
	ps := NewProfileService(st)
	in := domain.PublishedServiceInput{
		Name:           "A",
		TunnelID:       "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
		OriginPort:     8080,
		PublicHostname: "a.example.com",
	}
	if _, err := ps.Create(in); err != nil {
		t.Fatal(err)
	}
	in.Name = "B"
	in.PublicHostname = "b.example.com"
	if _, err := ps.Create(in); err == nil {
		t.Fatal("expected duplicate tunnel id error")
	}
}
