package cloudflare

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"tobiro/internal/domain"
	"tobiro/internal/sysexec"
)

var versionLine = regexp.MustCompile(`(\d{4})\.(\d+)\.(\d+)`)

// minTokenFileVersion is the minimum cloudflared release for --token-file on
// remotely-managed connectors per Cloudflare run parameters documentation.
var minTokenFileVersion = semver{year: 2025, major: 4, minor: 0}

type semver struct {
	year, major, minor int
}

func (a semver) atLeast(b semver) bool {
	if a.year != b.year {
		return a.year > b.year
	}
	if a.major != b.major {
		return a.major > b.major
	}
	return a.minor >= b.minor
}

// Version runs cloudflared version.
func Version(ctx context.Context, executable string) (string, error) {
	res, err := sysexec.Run(ctx, executable, "version")
	if err != nil {
		return "", fmt.Errorf("cloudflared version: %w", err)
	}
	line := strings.TrimSpace(res.Combined())
	if line == "" {
		return "", fmt.Errorf("cloudflared version returned no output")
	}
	return line, nil
}

func parseSemver(out string) (semver, error) {
	m := versionLine.FindStringSubmatch(out)
	if len(m) != 4 {
		return semver{}, fmt.Errorf("cannot parse cloudflared version from %q", out)
	}
	y, _ := strconv.Atoi(m[1])
	maj, _ := strconv.Atoi(m[2])
	min, _ := strconv.Atoi(m[3])
	return semver{year: y, major: maj, minor: min}, nil
}

// ValidateAuthMode checks the installed cloudflared can run the chosen auth mode.
func ValidateAuthMode(ctx context.Context, executable string, mode domain.TunnelAuthMode) error {
	out, err := Version(ctx, executable)
	if err != nil {
		return err
	}
	ver, err := parseSemver(out)
	if err != nil {
		return err
	}
	switch mode {
	case domain.TunnelAuthRemotelyManagedToken:
		if !ver.atLeast(minTokenFileVersion) {
			return fmt.Errorf(
				"cloudflared %s is too old for remotely-managed token files (need %04d.%d.%d or newer)",
				out, minTokenFileVersion.year, minTokenFileVersion.major, minTokenFileVersion.minor,
			)
		}
	default:
		return fmt.Errorf("unsupported tunnel auth mode %q", mode)
	}
	return nil
}