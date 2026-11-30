package cloudflare

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"tobiro/internal/sysexec"
)

var tunnelUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// FetchConnectorToken runs `cloudflared tunnel token <uuid>` using the local login
// certificate. The token is never logged by this package.
func FetchConnectorToken(ctx context.Context, executable, tunnelID string) (string, error) {
	id := strings.TrimSpace(tunnelID)
	if !tunnelUUIDPattern.MatchString(id) {
		return "", fmt.Errorf("tunnel id is not a valid UUID")
	}
	res, err := sysexec.Run(ctx, executable, "tunnel", "token", id)
	if err != nil {
		msg := sanitizeCloudflaredCLI(res.Combined())
		if msg == "" {
			msg = "could not fetch a connector token (run cloudflared tunnel login on this device first)"
		}
		return "", fmt.Errorf("%s", msg)
	}
	token := strings.TrimSpace(res.Stdout)
	if token == "" {
		msg := sanitizeCloudflaredCLI(res.Combined())
		return "", fmt.Errorf("cloudflared returned no connector token: %s", msg)
	}
	// Some builds print warnings to stdout; take the last non-empty line.
	if strings.Contains(token, "\n") {
		lines := strings.Split(token, "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			line := strings.TrimSpace(lines[i])
			if line != "" && !strings.HasPrefix(strings.ToLower(line), "wrn") {
				token = line
				break
			}
		}
	}
	if len(token) < 16 {
		return "", fmt.Errorf("cloudflared returned an unexpected connector token")
	}
	return token, nil
}

func sanitizeCloudflaredCLI(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Drop obvious secret-bearing lines if cloudflared ever echoes them.
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "eyj") && len(line) > 40 {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}