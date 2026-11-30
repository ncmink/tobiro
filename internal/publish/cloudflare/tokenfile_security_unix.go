//go:build !windows

package cloudflare

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func validateServiceID(serviceID string) error {
	id := strings.TrimSpace(serviceID)
	if id == "" {
		return fmt.Errorf("service id is empty")
	}
	if strings.Contains(id, string(filepath.Separator)) || strings.Contains(id, "..") {
		return fmt.Errorf("service id %q is invalid", id)
	}
	return nil
}

func secureCreatedTokenFile(f *os.File) error {
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	return nil
}