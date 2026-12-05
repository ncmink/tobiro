package domain

import "testing"

func TestNgrokAssignedValidatesWithoutTunnel(t *testing.T) {
	in := PublishedServiceInput{
		Name:       "svc",
		Provider:   PublishProviderNgrok,
		OriginPort: 8788,
		OriginPath: "/mcp",
		PublicPath: "/mcp",
	}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestNgrokPathOnlyAcceptsPublishedPathWithoutOriginPath(t *testing.T) {
	in := PublishedServiceInput{
		Name:       "svc",
		Provider:   PublishProviderNgrok,
		OriginPort: 8788,
		PublicPath: "/mcp",
	}
	in = in.Normalise()
	if in.OriginPath != "/mcp" {
		t.Fatalf("OriginPath = %q, want /mcp", in.OriginPath)
	}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestNgrokAllowsRootOrEmptyPath(t *testing.T) {
	for _, p := range []string{"", "/"} {
		in := PublishedServiceInput{
			Name:       "svc",
			Provider:   PublishProviderNgrok,
			OriginPort: 3000,
			PublicPath: p,
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("path %q: %v", p, err)
		}
	}
}

func TestNgrokRejectsUnknownProvider(t *testing.T) {
	in := PublishedServiceInput{
		Name:       "svc",
		Provider:   "relay",
		OriginPort: 80,
	}
	if err := in.Validate(); err == nil {
		t.Fatal("expected error")
	}
}