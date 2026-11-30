// Package cloudflare orchestrates the official cloudflared binary for Named Tunnels.
package cloudflare

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"tobiro/internal/sysexec"
)

// ClientInfo describes an installed cloudflared binary.
type ClientInfo struct {
	Path    string
	Version string
}

// DefaultBinaryNames searched on PATH per platform.
func DefaultBinaryNames() []string {
	return []string{"cloudflared"}
}

// Detect finds cloudflared on the machine.
func Detect(ctx context.Context, override string) (ClientInfo, error) {
	path := strings.TrimSpace(override)
	if path == "" {
		path = sysexec.LookPath("cloudflared")
	}
	if path == "" {
		switch runtime.GOOS {
		case "darwin":
			path = sysexec.FirstExisting(
				"/opt/homebrew/bin/cloudflared",
				"/usr/local/bin/cloudflared",
			)
		case "linux":
			path = sysexec.FirstExisting(
				"/usr/bin/cloudflared",
				"/usr/local/bin/cloudflared",
			)
		}
	}
	if path == "" || !sysexec.Exists(path) {
		return ClientInfo{}, fmt.Errorf("cloudflared is not installed: %w", ErrNotInstalled)
	}
	ver, err := Version(ctx, path)
	if err != nil {
		return ClientInfo{}, err
	}
	return ClientInfo{Path: path, Version: ver}, nil
}