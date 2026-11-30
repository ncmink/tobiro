//go:build windows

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
	if strings.ContainsAny(id, `\/.`) {
		return fmt.Errorf("service id %q is invalid", id)
	}
	return nil
}

func secureCreatedTokenFile(f *os.File) error {
	// os.Chmod on Windows sets the read-only attribute for owner; full DACL
	// hardening is applied via restrictTokenFileACL.
	if err := f.Chmod(0400); err != nil {
		return err
	}
	return restrictTokenFileACL(f.Name())
}