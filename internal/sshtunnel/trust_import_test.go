package sshtunnel

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"tobiro/internal/sshtunnel/sshtest"
)

func TestImportKnownHostsRejectsMalformedRecord(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	if err := os.WriteFile(src, []byte("|1|abc|xyz ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	added, err := ImportKnownHosts(src, dst)
	if err == nil {
		t.Fatal("malformed record must not be silently ignored")
	}
	if added != 0 {
		t.Fatalf("expected 0 imports, got %d", added)
	}
}
func TestImportRestrictedAndConflictingRecordsAtomic(t *testing.T) {
	s, err := sshtest.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s2, err := sshtest.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	_, _, k, _, _, _ := ssh.ParseKnownHosts([]byte(s.KnownHostsLine()))
	_, _, k2, _, _, _ := ssh.ParseKnownHosts([]byte(s2.KnownHostsLine()))
	dir := t.TempDir()
	dst, src := filepath.Join(dir, "dst"), filepath.Join(dir, "src")
	line := func(h string) string { return h + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) + "\n" }
	write := func(p, v string) {
		if err := os.WriteFile(p, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(src, line("alpha,beta,[example.org]:2222"))
	if n, err := ImportKnownHosts(src, dst); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if n, err := ImportKnownHosts(src, dst); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	before, _ := os.ReadFile(dst)
	for _, bad := range []string{"@revoked " + line("alpha"), "@cert-authority " + line("alpha"), line("*.example.org"), line(knownhosts.HashHostname("secret")), knownhosts.Line([]string{"alpha"}, k2)} {
		write(src, line("new")+bad)
		if n, err := ImportKnownHosts(src, dst); err == nil || n != 0 {
			t.Fatal("partially accepted restricted input")
		}
		got, _ := os.ReadFile(dst)
		if string(got) != string(before) {
			t.Fatal("trust changed after refusal")
		}
	}
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(dst); err != nil {
			t.Fatalf("trust store: %v", err)
		}
		return
	}
	info, err := os.Stat(dst)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("trust store permissions: mode=%o err=%v", info.Mode().Perm(), err)
	}
}
