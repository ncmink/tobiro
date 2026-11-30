package cloudflare

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tobiro/internal/domain"
	"tobiro/internal/sysexec"
)

var safeTunnelConfigName = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// ExpandConfigPath resolves a leading ~/ against the user's home directory.
func ExpandConfigPath(p string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// TunnelConfigPath returns the ingress YAML passed via --config. An explicit
// profile.TunnelConfigPath wins; otherwise ~/.cloudflared/tobiro-<name>.yaml
// written by the setup script is used when present (avoids mixing in the
// user's default config.yml).
func TunnelConfigPath(profile domain.PublishedServiceProfile) string {
	if explicit := strings.TrimSpace(profile.TunnelConfigPath); explicit != "" {
		return ExpandConfigPath(explicit)
	}
	for _, p := range AutoTunnelConfigCandidates(profile) {
		if sysexec.Exists(p) {
			return p
		}
	}
	return ""
}

// AutoTunnelConfigCandidates lists the paths auto-detection checks, in order.
func AutoTunnelConfigCandidates(profile domain.PublishedServiceProfile) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dir := filepath.Join(home, ".cloudflared")
	slug := func(s string) string {
		s = strings.TrimSpace(s)
		if s == "" {
			return ""
		}
		return safeTunnelConfigName.ReplaceAllString(s, "-")
	}
	var candidates []string
	if n := slug(profile.Name); n != "" {
		candidates = append(candidates, filepath.Join(dir, "tobiro-"+n+".yaml"))
	}
	if id := strings.TrimSpace(profile.TunnelID); id != "" {
		candidates = append(candidates, filepath.Join(dir, "tobiro-"+id+".yaml"))
	}
	return candidates
}

// IngressValidation is the result of `cloudflared tunnel ingress validate`
// (and optionally `ingress rule <url>`) for one config file.
type IngressValidation struct {
	ConfigPath string `json:"configPath"`
	Valid      bool   `json:"valid"`
	Output     string `json:"output"`
	RuleURL    string `json:"ruleUrl,omitempty"`
	RuleOutput string `json:"ruleOutput,omitempty"`
}

// ValidateIngress runs cloudflared's own ingress validator against configPath.
// A failing validator is reported in the result, not as an error; errors are
// reserved for problems running the check at all.
func ValidateIngress(ctx context.Context, executable, configPath, ruleURL string) (IngressValidation, error) {
	path := ExpandConfigPath(configPath)
	out := IngressValidation{ConfigPath: path}
	if path == "" {
		return out, fmt.Errorf("no tunnel config file to validate")
	}
	if !sysexec.Exists(path) {
		return out, fmt.Errorf("config file not found: %s", path)
	}
	res, err := sysexec.Run(ctx, executable, "tunnel", "--config", path, "ingress", "validate")
	out.Output = sanitizeCloudflaredCLI(res.Combined())
	out.Valid = err == nil
	if out.Output == "" && err != nil {
		out.Output = err.Error()
	}
	if u := strings.TrimSpace(ruleURL); out.Valid && u != "" {
		out.RuleURL = u
		rule, _ := sysexec.Run(ctx, executable, "tunnel", "--config", path, "ingress", "rule", u)
		out.RuleOutput = sanitizeCloudflaredCLI(rule.Combined())
	}
	return out, nil
}
