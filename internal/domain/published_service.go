package domain

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// PublishProvider identifies which tunnel connector Tobiro runs locally.
type PublishProvider string

const (
	PublishProviderCloudflare PublishProvider = "cloudflare"
)

// TunnelAuthMode describes how the user connected a Named Tunnel to Tobiro.
type TunnelAuthMode string

const (
	// TunnelAuthRemotelyManagedToken is a connector token from the Cloudflare
	// Dashboard (remotely-managed ingress). Tobiro stores it in the OS secret
	// store and passes it to cloudflared through a permissioned token file only.
	TunnelAuthRemotelyManagedToken TunnelAuthMode = "remotely_managed_token"
)

// PublishedServiceProfile describes one local service exposed through a tunnel.
//
// It is intentionally separate from VPNProfile: publication is transport to the
// public edge, not access into a customer network.
type PublishedServiceProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	Provider PublishProvider `json:"provider"`

	// TunnelID is the Cloudflare tunnel UUID (identity only — never a secret).
	TunnelID string `json:"tunnelId"`
	// TunnelName is an optional display name from the user's Cloudflare account.
	TunnelName string `json:"tunnelName,omitempty"`

	AuthMode TunnelAuthMode `json:"authMode"`

	// SecretRef points at the tunnel token in the OS credential store.
	// The token itself is never written to application data.
	SecretRef string `json:"secretRef"`

	OriginHost string `json:"originHost"`
	OriginPort int    `json:"originPort"`
	OriginPath string `json:"originPath,omitempty"`

	PublicHostname string `json:"publicHostname"`
	PublicPath     string `json:"publicPath,omitempty"`

	// CloudflaredPath optionally pins the cloudflared binary. Empty means detect.
	CloudflaredPath string `json:"cloudflaredPath,omitempty"`

	// TunnelConfigPath optionally pins the cloudflared ingress YAML passed via
	// --config. Empty means auto-detect ~/.cloudflared/tobiro-<name|uuid>.yaml.
	TunnelConfigPath string `json:"tunnelConfigPath,omitempty"`

	// MetricsListen is the loopback address passed to cloudflared --metrics.
	// It is used for connector readiness observations.
	MetricsListen string `json:"metricsListen"`

	AutoReconnect  bool `json:"autoReconnect,omitempty"`
	StartAtLaunch  bool `json:"startAtLaunch,omitempty"`
	AutoStartAdded bool `json:"-"` // guards against implicit auto-start on create

	// ConfigRevision increments when security-sensitive fields change; consent is
	// bound to this revision via ConsentConfigRevision.
	ConfigRevision int `json:"configRevision"`

	// ConsentConfigRevision is the profile revision the user last acknowledged.
	ConsentConfigRevision int `json:"consentConfigRevision,omitempty"`

	// PublicationAcknowledgedAt records explicit consent before exposing a service.
	PublicationAcknowledgedAt *time.Time `json:"publicationAcknowledgedAt,omitempty"`
	// TunnelRoutesAcknowledgedAt records that the user knows an imported tunnel
	// may expose additional dashboard routes Tobiro does not inspect.
	TunnelRoutesAcknowledgedAt *time.Time `json:"tunnelRoutesAcknowledgedAt,omitempty"`
	// ExposureScopeAcknowledgedAt records consent to the chosen ngrok exposure scope.
	ExposureScopeAcknowledgedAt *time.Time `json:"exposureScopeAcknowledgedAt,omitempty"`

	// NgrokDomainMode is assigned (default) or explicit HTTPS base URL.
	NgrokDomainMode NgrokDomainMode `json:"ngrokDomainMode,omitempty"`
	// NgrokEndpointURL is the explicit https base when NgrokDomainMode is explicit.
	NgrokEndpointURL string `json:"ngrokEndpointUrl,omitempty"`
	// ExposureScope limits forwarded paths for ngrok (path_only default).
	ExposureScope ExposureScope `json:"exposureScope,omitempty"`

	Notes     string    `json:"notes,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// OriginURL builds the loopback origin used for availability probes.
func (p PublishedServiceProfile) OriginURL() string {
	host := p.OriginHost
	if host == "" {
		host = defaultLoopbackHost
	}
	port := p.OriginPort
	if port == 0 {
		port = 80
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort(host, fmt.Sprint(port))}
	path := strings.TrimSpace(p.OriginPath)
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u.Path = path
	return u.String()
}

// PublicURL is the HTTPS endpoint users copy for remote clients (metadata only).
func (p PublishedServiceProfile) PublicURL() string {
	host := strings.TrimSpace(p.PublicHostname)
	if host == "" {
		return ""
	}
	u := url.URL{Scheme: "https", Host: host}
	path := strings.TrimSpace(p.PublicPath)
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u.Path = path
	return u.String()
}

const defaultLoopbackHost = "127.0.0.1"

var (
	publicHostPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,252}[A-Za-z0-9])?$`)
	originPathPattern = regexp.MustCompile(`^/(?:[A-Za-z0-9._~!$&'()*+,;=:@/-]|%[0-9A-Fa-f]{2})*$`)
)

// PublishedServiceInput is the user-editable shape for create/update.
type PublishedServiceInput struct {
	Name             string          `json:"name"`
	Provider         PublishProvider `json:"provider"`
	TunnelID         string          `json:"tunnelId"`
	TunnelName       string          `json:"tunnelName"`
	AuthMode         TunnelAuthMode  `json:"authMode"`
	OriginHost       string          `json:"originHost"`
	OriginPort       int             `json:"originPort"`
	OriginPath       string          `json:"originPath"`
	PublicHostname   string          `json:"publicHostname"`
	PublicPath       string          `json:"publicPath"`
	CloudflaredPath  string          `json:"cloudflaredPath"`
	TunnelConfigPath string          `json:"tunnelConfigPath"`
	MetricsListen    string          `json:"metricsListen"`
	AutoReconnect    bool            `json:"autoReconnect"`
	StartAtLaunch    bool            `json:"startAtLaunch"`
	Notes            string          `json:"notes"`

	NgrokDomainMode  NgrokDomainMode `json:"ngrokDomainMode"`
	NgrokEndpointURL string          `json:"ngrokEndpointUrl"`
	ExposureScope    ExposureScope   `json:"exposureScope"`
}

// Normalise trims fields and applies defaults.
func (in PublishedServiceInput) Normalise() PublishedServiceInput {
	in.Name = strings.TrimSpace(in.Name)
	in.TunnelID = strings.TrimSpace(in.TunnelID)
	in.TunnelName = strings.TrimSpace(in.TunnelName)
	in.OriginHost = strings.TrimSpace(in.OriginHost)
	in.OriginPath = strings.TrimSpace(in.OriginPath)
	in.PublicHostname = strings.TrimSpace(strings.ToLower(in.PublicHostname))
	in.PublicPath = strings.TrimSpace(in.PublicPath)
	in.CloudflaredPath = strings.TrimSpace(in.CloudflaredPath)
	in.TunnelConfigPath = strings.TrimSpace(in.TunnelConfigPath)
	in.MetricsListen = strings.TrimSpace(in.MetricsListen)
	in.Notes = strings.TrimSpace(in.Notes)
	normaliseNgrok(&in)

	if in.OriginHost == "" {
		in.OriginHost = defaultLoopbackHost
	}
	if in.Provider == "" {
		in.Provider = PublishProviderCloudflare
	}
	if in.AuthMode == "" {
		in.AuthMode = TunnelAuthRemotelyManagedToken
	}
	return in
}

// Validate rejects unsafe or incomplete publication configuration.
func (in PublishedServiceInput) Validate() error {
	in = in.Normalise()

	if in.Name == "" {
		return errors.New("name is required")
	}
	if len(in.Name) > 128 {
		return errors.New("name is too long (max 128 characters)")
	}
	switch in.Provider {
	case PublishProviderCloudflare:
		return validateCloudflareInput(in)
	case PublishProviderNgrok:
		return validateNgrokInput(in)
	default:
		return fmt.Errorf("unknown publish provider %q", in.Provider)
	}
}

func validateCloudflareInput(in PublishedServiceInput) error {
	if in.TunnelID == "" {
		return errors.New("tunnel id is required")
	}
	if len(in.TunnelID) > 128 {
		return errors.New("tunnel id is too long")
	}
	if err := validateTunnelIdentity(in.TunnelID); err != nil {
		return err
	}
	if in.AuthMode != TunnelAuthRemotelyManagedToken {
		return fmt.Errorf("unsupported tunnel auth mode %q", in.AuthMode)
	}
	if err := validateLoopbackOrigin(in.OriginHost, in.OriginPort, in.OriginPath); err != nil {
		return err
	}
	if err := validatePublicEndpoint(in.PublicHostname, in.PublicPath); err != nil {
		return err
	}
	if in.CloudflaredPath != "" {
		if err := ValidateExecutablePath(in.CloudflaredPath); err != nil {
			return err
		}
	}
	if in.MetricsListen != "" {
		if err := validateLoopbackMetrics(in.MetricsListen); err != nil {
			return err
		}
	}
	if in.TunnelConfigPath != "" {
		if err := ValidateTunnelConfigPath(in.TunnelConfigPath); err != nil {
			return err
		}
	}
	if len(in.Notes) > 2000 {
		return errors.New("notes are too long (max 2000 characters)")
	}
	return nil
}

func commonPublicationFieldChecks(in PublishedServiceInput) error {
	if in.Name == "" {
		return errors.New("name is required")
	}
	if len(in.Name) > 128 {
		return errors.New("name is too long (max 128 characters)")
	}
	if len(in.Notes) > 2000 {
		return errors.New("notes are too long (max 2000 characters)")
	}
	return nil
}

// ValidateTunnelConfigPath accepts an absolute or ~/ path to a .yml/.yaml file.
func ValidateTunnelConfigPath(p string) error {
	p = strings.TrimSpace(p)
	if len(p) > 1024 {
		return errors.New("tunnel config path is too long")
	}
	if strings.ContainsAny(p, "\x00\n\r") {
		return errors.New("tunnel config path contains invalid characters")
	}
	if !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "~/") && !isWindowsAbsPath(p) {
		return errors.New("tunnel config path must be absolute or start with ~/")
	}
	lower := strings.ToLower(p)
	if !strings.HasSuffix(lower, ".yml") && !strings.HasSuffix(lower, ".yaml") {
		return errors.New("tunnel config path must point at a .yml or .yaml file")
	}
	return nil
}

func isWindowsAbsPath(p string) bool {
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func validateTunnelIdentity(id string) error {
	if strings.ContainsAny(id, " \t\n\r;&|$`\"") {
		return fmt.Errorf("tunnel id %q contains invalid characters", id)
	}
	return nil
}

// IsLoopbackOriginURL reports whether raw is a plain http URL on a loopback host.
func IsLoopbackOriginURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	port := 80
	if p := u.Port(); p != "" {
		if _, err := fmt.Sscanf(p, "%d", &port); err != nil {
			return false
		}
	}
	return validateLoopbackOrigin(u.Hostname(), port, u.Path) == nil
}

func validateLoopbackOrigin(host string, port int, path string) error {
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		if host != "localhost" {
			return fmt.Errorf("origin host %q must be loopback (127.0.0.1 or localhost)", host)
		}
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("origin port must be between 1 and 65535, got %d", port)
	}
	if path != "" {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		if !originPathPattern.MatchString(path) {
			return fmt.Errorf("origin path %q contains invalid characters", path)
		}
		if strings.Contains(path, "@") || strings.Contains(path, "//") {
			return errors.New("origin path must not contain credentials")
		}
	}
	return nil
}

func validatePublicEndpoint(host, path string) error {
	if host == "" {
		return errors.New("public hostname is required")
	}
	if strings.Contains(host, "@") || strings.Contains(host, "/") {
		return errors.New("public hostname must not contain credentials or paths")
	}
	if !publicHostPattern.MatchString(host) {
		return fmt.Errorf("public hostname %q is invalid", host)
	}
	if path != "" {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		if !originPathPattern.MatchString(path) {
			return fmt.Errorf("public path %q contains invalid characters", path)
		}
	}
	return nil
}

func validateLoopbackMetrics(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("metrics listen address %q: %w", addr, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		if host != "localhost" {
			return fmt.Errorf("metrics address must be loopback, got %q", host)
		}
	}
	var port int
	if _, err := fmt.Sscanf(portStr, "%d", &port); err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("metrics port must be between 1 and 65535")
	}
	return nil
}

// DefaultMetricsListen picks a stable loopback metrics port from service id.
func DefaultMetricsListen(serviceID string) string {
	// Simple deterministic port in a reserved local range.
	h := uint32(0)
	for _, b := range []byte(serviceID) {
		h = h*31 + uint32(b)
	}
	port := 45600 + int(h%200)
	return net.JoinHostPort(defaultLoopbackHost, fmt.Sprint(port))
}

// ProcessState tracks the owned cloudflared child.
type ProcessState string

const (
	ProcessStopped  ProcessState = "stopped"
	ProcessStarting ProcessState = "starting"
	ProcessRunning  ProcessState = "running"
	ProcessStopping ProcessState = "stopping"
	ProcessFailed   ProcessState = "failed"
)

// TunnelConnectivity is edge connector health (not inferred from process alone).
type TunnelConnectivity string

const (
	TunnelUnknown      TunnelConnectivity = "unknown"
	TunnelConnecting   TunnelConnectivity = "connecting"
	TunnelConnected    TunnelConnectivity = "connected"
	TunnelDisconnected TunnelConnectivity = "disconnected"
	TunnelFailed       TunnelConnectivity = "failed"
)

// OriginAvailability is whether the configured loopback origin answers probes.
type OriginAvailability string

const (
	OriginUnknown     OriginAvailability = "unknown"
	OriginChecking    OriginAvailability = "checking"
	OriginAvailable   OriginAvailability = "available"
	OriginUnavailable OriginAvailability = "unavailable"
)

// PublicVerification reports optional HTTPS checks to the public hostname.
//
// Tobiro does not validate remotely-managed dashboard routes; reachability of
// the hostname/path the user entered may still be unverified.
type PublicVerification string

const (
	PublicUnknown     PublicVerification = "unknown"
	PublicUnverified  PublicVerification = "unverified"
	PublicReachable   PublicVerification = "reachable"
	PublicUnreachable PublicVerification = "unreachable"
	// PublicHTTPError means the edge answered, but with 404 or 5xx — the route
	// or the local app does not serve this URL.
	PublicHTTPError PublicVerification = "http_error"
)

// PublicationRuntime is in-memory state for one publication.
type PublicationRuntime struct {
	ServiceID string `json:"serviceId"`

	Process ProcessState       `json:"process"`
	Tunnel  TunnelConnectivity `json:"tunnel"`
	Origin  OriginAvailability `json:"origin"`
	Public  PublicVerification `json:"public"`

	Detail string `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"`

	StartedAt *time.Time `json:"startedAt,omitempty"`

	// ConfirmedPublicURL is set at runtime when the connector reports the public HTTPS URL.
	ConfirmedPublicURL string `json:"confirmedPublicUrl,omitempty"`
}

// PublicationStatusView is the frontend-facing snapshot (P2); used in tests now.
type PublicationStatusView struct {
	Profile PublishedServiceProfile `json:"profile"`
	Runtime PublicationRuntime      `json:"runtime"`
	LogTail []string                `json:"logTail,omitempty"`
}
