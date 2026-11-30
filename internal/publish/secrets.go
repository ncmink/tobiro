package publish

import (
	"fmt"
	"strings"

	"tobiro/internal/logging"
	"tobiro/internal/security"
)

// TunnelSecrets reads and writes connector tokens in the OS credential store.
type TunnelSecrets struct {
	secrets security.SecureCredentialStore
	log     *logging.Logger
}

// NewTunnelSecrets prepares the helper.
func NewTunnelSecrets(secrets security.SecureCredentialStore, log *logging.Logger) *TunnelSecrets {
	return &TunnelSecrets{secrets: secrets, log: log}
}

// SetTunnelToken stores the remotely-managed tunnel token for a service profile.
func (t *TunnelSecrets) SetTunnelToken(secretRef, token string) error {
	secretRef = strings.TrimSpace(secretRef)
	token = strings.TrimSpace(token)
	if secretRef == "" {
		return fmt.Errorf("secret reference is required")
	}
	if token == "" {
		return fmt.Errorf("tunnel token is required")
	}
	release := t.log.Protect(token)
	defer release()
	return t.secrets.Set(secretRef, security.SecretWrite{
		Value:   token,
		Comment: "Tobiro Cloudflare tunnel connector token",
	})
}

// GetTunnelToken materialises the token for one connector start. Callers must
// not log the returned value and should write it to a permissioned file only.
func (t *TunnelSecrets) GetTunnelToken(secretRef string) (string, error) {
	release := t.log.Protect("") // placeholder until value is known
	defer release()
	token, err := t.secrets.Get(secretRef)
	if err != nil {
		return "", err
	}
	release()
	release = t.log.Protect(token)
	defer release()
	return token, nil
}

// DeleteTunnelToken removes the stored token.
func (t *TunnelSecrets) DeleteTunnelToken(secretRef string) error {
	return t.secrets.Delete(secretRef)
}

// HasTunnelToken reports whether a token is stored without returning it.
func (t *TunnelSecrets) HasTunnelToken(secretRef string) bool {
	return t.secrets.Has(secretRef)
}