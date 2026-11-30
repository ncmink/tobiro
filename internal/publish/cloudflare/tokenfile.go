package cloudflare

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const tokenFileSuffix = ".token"

var errTokenFileExists = errors.New("token file already exists")

// TokenDir resolves the directory for runtime tunnel token files.
func TokenDir() (string, error) {
	base := strings.TrimSpace(os.Getenv("TOBIRO_TUNNEL_TOKEN_DIR"))
	if base == "" {
		var err error
		base, err = os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("resolve cache dir: %w", err)
		}
		base = filepath.Join(base, "tobiro", "tunnel-tokens")
	}
	base, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", fmt.Errorf("create token dir: %w", err)
	}
	return base, nil
}

// WriteTokenFile writes the connector token to a permissioned file for
// cloudflared --token-file. The caller must invoke the returned cleanup on stop.
func WriteTokenFile(serviceID, token string) (path string, cleanup func(), err error) {
	if err := validateServiceID(serviceID); err != nil {
		return "", nil, err
	}
	dir, err := TokenDir()
	if err != nil {
		return "", nil, err
	}
	path = filepath.Join(dir, serviceID+tokenFileSuffix)
	path = filepath.Clean(path)
	if !strings.HasPrefix(path, filepath.Clean(dir)+string(filepath.Separator)) {
		return "", nil, fmt.Errorf("token path escapes token directory")
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return "", nil, errTokenFileExists
		}
		return "", nil, fmt.Errorf("create token file: %w", err)
	}
	if _, err := io.WriteString(f, token); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", nil, fmt.Errorf("write token file: %w", err)
	}
	if err := secureCreatedTokenFile(f); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", nil, err
	}
	cleanup = func() { _ = os.Remove(path) }
	return path, cleanup, nil
}

// RecoverStaleTokenFiles removes leftover token files from an earlier run.
// Call only during single-instance startup before connectors start.
func RecoverStaleTokenFiles() error {
	dir, err := TokenDir()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), tokenFileSuffix) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
	return nil
}