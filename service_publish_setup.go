package main

import (
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"tobiro/internal/domain"
	publishscripts "tobiro/scripts/publish"
)

// PublishSetupInput carries the dialog values that prefill the setup script.
type PublishSetupInput struct {
	// Platform is "darwin", "linux" or "windows". Empty means this device.
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Hostname string `json:"hostname"`
	Origin   string `json:"origin"`
	Path     string `json:"path"`
}

// PublishSetupScriptView is a ready-to-run tunnel setup script.
type PublishSetupScriptView struct {
	Platform       string `json:"platform"`
	DevicePlatform string `json:"devicePlatform"`
	Shell          string `json:"shell"`
	FileName       string `json:"fileName"`
	Script         string `json:"script"`
	// PasteCommand writes the script to a temp file and runs it with the
	// prefilled arguments; it is safe to paste into a terminal as-is.
	PasteCommand string `json:"pasteCommand"`
	// RunCommand runs a saved copy of the script.
	RunCommand string `json:"runCommand"`
}

var (
	setupNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	setupHostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	setupPathPattern = regexp.MustCompile(`^/[A-Za-z0-9._~/-]*$`)
)

func setupTunnelName(name string) string {
	slug := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		case r == ' ':
			return '-'
		}
		return -1
	}, strings.TrimSpace(name))
	slug = strings.Trim(slug, "-.")
	if slug == "" {
		return "tobiro-mcp"
	}
	if len(slug) > 64 {
		slug = slug[:64]
	}
	return slug
}

func normaliseSetupInput(in PublishSetupInput) (PublishSetupInput, error) {
	in.Platform = strings.TrimSpace(in.Platform)
	if in.Platform == "" {
		in.Platform = runtime.GOOS
	}
	switch in.Platform {
	case "darwin", "linux", "windows":
	default:
		return in, fmt.Errorf("unsupported platform %q", in.Platform)
	}
	in.Name = setupTunnelName(in.Name)
	if !setupNamePattern.MatchString(in.Name) {
		return in, fmt.Errorf("tunnel name may only use letters, digits, . _ -")
	}
	in.Hostname = strings.ToLower(strings.TrimSpace(in.Hostname))
	if in.Hostname != "" && !setupHostPattern.MatchString(in.Hostname) {
		return in, fmt.Errorf("public hostname %q is not a valid DNS name", in.Hostname)
	}
	in.Origin = strings.TrimSpace(in.Origin)
	if in.Origin == "" {
		in.Origin = "http://127.0.0.1:17890"
	}
	if !domain.IsLoopbackOriginURL(in.Origin) {
		return in, fmt.Errorf("local origin must be a loopback URL such as http://127.0.0.1:17890")
	}
	in.Path = strings.TrimSpace(in.Path)
	if in.Path == "" {
		in.Path = "/"
	}
	if !setupPathPattern.MatchString(in.Path) {
		return in, fmt.Errorf("endpoint path %q contains unsupported characters", in.Path)
	}
	return in, nil
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// GetPublishSetupScript returns the tunnel setup script for a platform with
// the dialog values filled in as arguments. No secrets are involved: the
// script uses the user's own `cloudflared tunnel login`.
func (a *App) GetPublishSetupScript(input PublishSetupInput) (PublishSetupScriptView, error) {
	in, err := normaliseSetupInput(input)
	if err != nil {
		return PublishSetupScriptView{}, err
	}
	view := PublishSetupScriptView{Platform: in.Platform, DevicePlatform: runtime.GOOS}
	if in.Platform == "windows" {
		args := fmt.Sprintf("-Name %s -Origin %s -Path %s", psQuote(in.Name), psQuote(in.Origin), psQuote(in.Path))
		if in.Hostname != "" {
			args += " -Hostname " + psQuote(in.Hostname)
		}
		view.Shell = "PowerShell"
		view.FileName = "tobiro-create-tunnel.ps1"
		view.Script = publishscripts.PowerShell
		view.RunCommand = "powershell -ExecutionPolicy Bypass -File .\\" + view.FileName + " " + args
		view.PasteCommand = "$tobiroScript = @'\n" + strings.TrimRight(publishscripts.PowerShell, "\n") + "\n'@\n" +
			"$tobiroFile = Join-Path $env:TEMP '" + view.FileName + "'\n" +
			"Set-Content -Path $tobiroFile -Value $tobiroScript -Encoding UTF8\n" +
			"powershell -ExecutionPolicy Bypass -File $tobiroFile " + args + "\n"
		return view, nil
	}
	args := fmt.Sprintf("--name %s --origin %s --path %s", shQuote(in.Name), shQuote(in.Origin), shQuote(in.Path))
	if in.Hostname != "" {
		args += " --hostname " + shQuote(in.Hostname)
	}
	view.Shell = "bash"
	view.FileName = "tobiro-create-tunnel.sh"
	view.Script = publishscripts.Bash
	view.RunCommand = "bash ./" + view.FileName + " " + args
	view.PasteCommand = "cat > \"${TMPDIR:-/tmp}/" + view.FileName + "\" <<'TOBIRO_SCRIPT_EOF'\n" +
		strings.TrimRight(publishscripts.Bash, "\n") + "\nTOBIRO_SCRIPT_EOF\n" +
		"bash \"${TMPDIR:-/tmp}/" + view.FileName + "\" " + args + "\n"
	return view, nil
}

// SavePublishSetupScript writes the setup script to a user-chosen file.
func (a *App) SavePublishSetupScript(input PublishSetupInput) (string, error) {
	view, err := a.GetPublishSetupScript(input)
	if err != nil {
		return "", err
	}
	dialog := application.Get().Dialog.SaveFile()
	dialog.SetMessage("Save Cloudflare tunnel setup script")
	dialog.SetFilename(view.FileName)
	dialog.CanCreateDirectories(true)
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("could not open the save dialog: %w", err)
	}
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	if err := os.WriteFile(path, []byte(view.Script), 0o755); err != nil {
		return "", fmt.Errorf("could not write %s: %w", path, err)
	}
	a.log.Info("Saved tunnel setup script to %s", path)
	return path, nil
}
