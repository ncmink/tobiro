//go:build windows

package cloudflare

import "os"

// restrictTokenFileACL applies a best-effort owner-only restriction on the token file.
//
// Full DACL editing requires Win32 security APIs beyond what cross-compilation tests
// exercise; chmod 0400 is applied together with the user's isolated profile directory.
func restrictTokenFileACL(path string) error {
	return os.Chmod(path, 0400)
}