package cloudflare

import (
	"context"
	"fmt"
	"strings"

	"tobiro/internal/domain"
)

// RunArgs builds an argument vector for a remotely-managed Named Tunnel connector.
//
// The tunnel token is never included in argv — only the path to a token file.
func RunArgs(_ context.Context, profile domain.PublishedServiceProfile, tokenFilePath string) ([]string, error) {
	if profile.AuthMode != domain.TunnelAuthRemotelyManagedToken {
		return nil, fmt.Errorf("unsupported auth mode %q", profile.AuthMode)
	}
	if tokenFilePath == "" {
		return nil, fmt.Errorf("token file path is required")
	}
	// Flag order matches cloudflared: tunnel-level flags (--config, --metrics,
	// --no-autoupdate) must appear before "run"; run-level flags follow.
	cfg := TunnelConfigPath(profile)
	args := []string{"tunnel", "--no-autoupdate"}
	if cfg != "" {
		args = append(args, "--config", cfg)
	}
	if profile.MetricsListen != "" {
		args = append(args, "--metrics", profile.MetricsListen)
	}
	args = append(args, "run", "--token-file", tokenFilePath)
	// When a Tobiro-managed config carries ingress rules, do not pass --url.
	if cfg == "" && profile.OriginHost != "" {
		args = append(args, "--url", profile.OriginURL())
	}
	// Tunnel UUID as positional arg helps cloudflared disambiguate; safe after validation.
	if id := strings.TrimSpace(profile.TunnelID); id != "" {
		args = append(args, id)
	}
	return args, nil
}