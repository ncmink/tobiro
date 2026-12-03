package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SSHSecurityPolicy controls which key-exchange algorithms Tobiro offers.
type SSHSecurityPolicy string

const (
	SSHPolicyAutomatic  SSHSecurityPolicy = "automatic"
	SSHPolicyPreferPQC  SSHSecurityPolicy = "prefer_pqc"
	SSHPolicyRequirePQC SSHSecurityPolicy = "require_pqc"
	SSHPolicyCustom     SSHSecurityPolicy = "custom"
)

// NormalizeSSHSecurityPolicy treats empty as automatic (backward compatible).
func NormalizeSSHSecurityPolicy(p SSHSecurityPolicy) SSHSecurityPolicy {
	if strings.TrimSpace(string(p)) == "" {
		return SSHPolicyAutomatic
	}
	return SSHSecurityPolicy(strings.TrimSpace(string(p)))
}

func (p SSHSecurityPolicy) Valid() bool {
	switch NormalizeSSHSecurityPolicy(p) {
	case SSHPolicyAutomatic, SSHPolicyPreferPQC, SSHPolicyRequirePQC, SSHPolicyCustom:
		return true
	default:
		return false
	}
}

func (p SSHSecurityPolicy) DisplayName() string {
	switch NormalizeSSHSecurityPolicy(p) {
	case SSHPolicyPreferPQC:
		return "Prefer Post-Quantum"
	case SSHPolicyRequirePQC:
		return "Require Post-Quantum"
	case SSHPolicyCustom:
		return "Custom"
	default:
		return "Automatic"
	}
}

// SSHSecuritySettings is persisted on SSH profiles.
type SSHSecuritySettings struct {
	Policy        SSHSecurityPolicy `json:"policy,omitempty"`
	KexAlgorithms []string          `json:"kexAlgorithms,omitempty"`
}

func (s SSHSecuritySettings) Normalise() SSHSecuritySettings {
	out := SSHSecuritySettings{
		Policy: NormalizeSSHSecurityPolicy(s.Policy),
	}
	if out.Policy != SSHPolicyCustom {
		return out
	}
	seen := make(map[string]struct{})
	for _, raw := range s.KexAlgorithms {
		name := strings.TrimSpace(strings.ToLower(raw))
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out.KexAlgorithms = append(out.KexAlgorithms, name)
	}
	return out
}

var sshKexNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.@+-]{0,63}$`)

func (s SSHSecuritySettings) Validate() error {
	s = s.Normalise()
	if !s.Policy.Valid() {
		return fmt.Errorf("unknown SSH security policy %q", s.Policy)
	}
	if s.Policy != SSHPolicyCustom {
		return nil
	}
	if len(s.KexAlgorithms) == 0 {
		return errors.New("custom SSH security policy needs at least one key exchange algorithm")
	}
	if len(s.KexAlgorithms) > 16 {
		return errors.New("at most 16 key exchange algorithms are allowed")
	}
	for _, name := range s.KexAlgorithms {
		if !sshKexNamePattern.MatchString(name) {
			return fmt.Errorf("invalid key exchange algorithm name %q", name)
		}
	}
	return nil
}

// Recognized post-quantum hybrid key exchange names (classification and docs).
// Tobiro's SSH engine may implement only a subset.
var (
	KexMLKEM768X25519         = "mlkem768x25519-sha256"
	KexSNTRUP761X25519        = "sntrup761x25519-sha512"
	KexSNTRUP761X25519OpenSSH = "sntrup761x25519-sha512@openssh.com"
)

var recognizedPQCKex = []string{
	KexMLKEM768X25519,
	KexSNTRUP761X25519,
	KexSNTRUP761X25519OpenSSH,
}

// IsRecognizedPQCKex reports whether name is a known PQC hybrid algorithm id.
func IsRecognizedPQCKex(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return slices.Contains(recognizedPQCKex, name)
}

// SSHKexStatus classifies negotiated key exchange for display.
type SSHKexStatus string

const (
	SSHKexDisconnected   SSHKexStatus = "disconnected"
	SSHKexNegotiating    SSHKexStatus = "negotiating"
	SSHKexPQCHybrid      SSHKexStatus = "pqc_hybrid"
	SSHKexClassicalOnly  SSHKexStatus = "classical_only"
	SSHKexUnknown        SSHKexStatus = "unknown"
	SSHKexPolicyRejected SSHKexStatus = "policy_rejected"
)

// ClassifyKex maps a negotiated key-exchange name to a display status.
func ClassifyKex(name string) SSHKexStatus {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return SSHKexUnknown
	}
	if IsRecognizedPQCKex(name) {
		return SSHKexPQCHybrid
	}
	switch name {
	case "curve25519-sha256", "curve25519-sha256@libssh.org",
		"ecdh-sha2-nistp256", "ecdh-sha2-nistp384", "ecdh-sha2-nistp521",
		"diffie-hellman-group14-sha256", "diffie-hellman-group16-sha512",
		"diffie-hellman-group-exchange-sha256",
		"diffie-hellman-group14-sha1", "diffie-hellman-group1-sha1",
		"diffie-hellman-group-exchange-sha1":
		return SSHKexClassicalOnly
	default:
		return SSHKexUnknown
	}
}

// SSHConnectionSecurity is runtime metadata for one live SSH handshake (not persisted).
type SSHConnectionSecurity struct {
	Status SSHKexStatus      `json:"status"`
	Policy SSHSecurityPolicy `json:"policy"`

	KeyExchange             string `json:"keyExchange,omitempty"`
	HostKeyAlgorithm        string `json:"hostKeyAlgorithm,omitempty"`
	VerifiedHostFingerprint string `json:"verifiedHostFingerprint,omitempty"`
	ClientAuthenticated     bool   `json:"clientAuthenticated,omitempty"`
	RemoteEndpoint          string `json:"remoteEndpoint,omitempty"`
	CipherClientToServer    string `json:"cipherClientToServer,omitempty"`
	CipherServerToClient    string `json:"cipherServerToClient,omitempty"`
	MACClientToServer       string `json:"macClientToServer,omitempty"`
	MACServerToClient       string `json:"macServerToClient,omitempty"`

	NegotiatedAt *time.Time `json:"negotiatedAt,omitempty"`
	Error        string     `json:"error,omitempty"`
}

// NegotiatingSecurity returns a placeholder while the handshake runs.
func NegotiatingSecurity(policy SSHSecurityPolicy) SSHConnectionSecurity {
	return SSHConnectionSecurity{
		Status: SSHKexNegotiating,
		Policy: NormalizeSSHSecurityPolicy(policy),
	}
}
