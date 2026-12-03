package sshtunnel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func (r *rig) trustAnotherKey(t *testing.T, extra string) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(r.knownHosts), 0o700); err != nil {
		t.Fatal(err)
	}
	stale := knownhosts.Line([]string{knownhosts.Normalize(r.server.Addr())}, signer.PublicKey())
	path := r.knownHosts
	if err := os.WriteFile(path, []byte(extra+stale+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return ssh.FingerprintSHA256(signer.PublicKey())
}

func TestChangedHostKeyCanBeReviewedAndReplaced(t *testing.T) {
	r := newRig(t)
	const other = "other.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n"
	staleFingerprint := r.trustAnotherKey(t, other)

	_, err := r.manager.Connect(context.Background(), "p1", "c1")
	if KindOf(err) != FailHostKeyChanged {
		t.Fatalf("connect error = %v, want host key changed", err)
	}

	change, ok := r.manager.ChangedHostKey("p1")
	if !ok {
		t.Fatal("expected a host key change to review")
	}
	if change.Fingerprint != r.server.Fingerprint() {
		t.Errorf("new fingerprint = %s, want %s", change.Fingerprint, r.server.Fingerprint())
	}
	if len(change.Previous) != 1 || change.Previous[0].Fingerprint != staleFingerprint {
		t.Fatalf("previous = %+v, want %s", change.Previous, staleFingerprint)
	}

	if err := r.manager.ReplaceHostKey("p1", staleFingerprint, change.SessionID, change.Generation); err == nil {
		t.Fatal("replacing with a fingerprint other than the reviewed one must fail")
	}
	if err := r.manager.ReplaceHostKey("p1", change.Fingerprint, change.SessionID, change.Generation); err != nil {
		t.Fatalf("replace: %v", err)
	}

	path := r.knownHosts
	backup, err := os.ReadFile(path + ".old")
	if err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if !strings.Contains(string(backup), other) {
		t.Error("backup does not hold the original file")
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(updated), other) {
		t.Errorf("unrelated host entry was not kept:\n%s", updated)
	}
	if strings.Count(string(updated), "\n") != 2 {
		t.Errorf("expected the other host plus the new key:\n%s", updated)
	}
	if _, ok := r.manager.ChangedHostKey("p1"); ok {
		t.Error("the change should be cleared once replaced")
	}

	if _, err := r.manager.Connect(context.Background(), "p1", "c1"); err != nil {
		t.Fatalf("reconnect after replace: %v", err)
	}
	select {
	case req := <-r.prompter.asked:
		t.Fatalf("the replaced key must not be asked about again: %+v", req)
	default:
	}
}

func TestReplaceHostKeyRefusesAnEditedFile(t *testing.T) {
	r := newRig(t)
	r.trustAnotherKey(t, "")

	if _, err := r.manager.Connect(context.Background(), "p1", "c1"); KindOf(err) != FailHostKeyChanged {
		t.Fatalf("connect error = %v, want host key changed", err)
	}
	change, _ := r.manager.ChangedHostKey("p1")

	path := r.knownHosts
	if err := os.WriteFile(path, []byte("# edited by hand\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.manager.ReplaceHostKey("p1", change.Fingerprint, change.SessionID, change.Generation); err == nil {
		t.Fatal("expected replace to refuse a file that changed after the refusal")
	}
	got, _ := os.ReadFile(path)
	if string(got) != "# edited by hand\n" {
		t.Errorf("file was modified: %q", got)
	}
}
