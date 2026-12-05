package publish

import (
	"fmt"
	"strings"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/security"
)

// NgrokSecrets stores the shared ngrok account authtoken.
type NgrokSecrets struct {
	secrets security.SecureCredentialStore
	log     *logging.Logger
}

// NewNgrokSecrets prepares the helper.
func NewNgrokSecrets(secrets security.SecureCredentialStore, log *logging.Logger) *NgrokSecrets {
	return &NgrokSecrets{secrets: secrets, log: log}
}

// SetAuthtoken stores the ngrok account token.
func (n *NgrokSecrets) SetAuthtoken(token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("ngrok authtoken is required")
	}
	release := n.log.Protect(token)
	defer release()
	return n.secrets.Set(domain.NgrokAuthtokenRef, security.SecretWrite{
		Value:   token,
		Comment: "Tobiro ngrok account authtoken",
	})
}

// GetAuthtoken materialises the token for connector start.
func (n *NgrokSecrets) GetAuthtoken() (string, error) {
	token, err := n.secrets.Get(domain.NgrokAuthtokenRef)
	if err != nil {
		return "", err
	}
	release := n.log.Protect(token)
	defer release()
	return token, nil
}

// DeleteAuthtoken removes the stored token.
func (n *NgrokSecrets) DeleteAuthtoken() error {
	return n.secrets.Delete(domain.NgrokAuthtokenRef)
}

// HasAuthtoken reports whether a token is stored.
func (n *NgrokSecrets) HasAuthtoken() bool {
	return n.secrets.Has(domain.NgrokAuthtokenRef)
}
