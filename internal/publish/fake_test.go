package publish

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func buildFakeCloudflared(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	srcDir := filepath.Join(filepath.Dir(file), "testsupport", "fakecloudflared")
	out := filepath.Join(t.TempDir(), "cloudflared")
	cmd := exec.Command("go", "build", "-o", out, srcDir)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if outBytes, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake cloudflared: %v\n%s", err, outBytes)
	}
	return out
}