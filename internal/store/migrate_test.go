package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSchemaV3MigratesToV4WithEmptyPublishedServices(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	raw := `{
  "schemaVersion": 3,
  "profiles": [{"id":"p1","name":"VPN","provider":"tailscale"}],
  "credentials": [],
  "preferences": {},
  "groups": {}
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	s.Read(func(d *Data) {
		if d.SchemaVersion != schemaVer {
			t.Fatalf("schemaVersion = %d, want %d", d.SchemaVersion, schemaVer)
		}
		if d.PublishedServices == nil {
			t.Fatal("PublishedServices should be non-nil slice")
		}
		if len(d.Profiles) != 1 {
			t.Fatalf("profiles = %d, want 1", len(d.Profiles))
		}
	})

	// In-memory migration only on load; disk is rewritten on the next persist.
}