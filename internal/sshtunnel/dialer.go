// Package sshtunnel reaches a customer network through SSH local port
// forwarding, for the case where the firewall opens port 22 and nothing else.
//
// It is a peer of internal/vpn rather than a provider inside it. A VPN adapter
// orchestrates software someone else installed; this package speaks the
// protocol itself, in this process, using golang.org/x/crypto/ssh. There is no
// child `ssh` to lose track of, no window to leave open, and the local ports it
// lends are closed the moment the tunnel is.
//
// Nothing here writes a secret anywhere. A key passphrase or password arrives
// on the credential for the duration of one connect call and is released with it.
package sshtunnel

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/sshcore"
)

// dialTimeout bounds a single connection attempt. A firewall that drops packets
// silently is the normal failure here, and it looks exactly like a hang.
const dialTimeout = 20 * time.Second

func authPrompter(p Prompter) sshcore.AuthPrompter {
	if p == nil {
		return nil
	}
	ap, ok := p.(sshcore.AuthPrompter)
	if !ok {
		return nil
	}
	return ap
}

// clientConfig turns a profile and one credential into everything the dialler needs.
func clientConfig(ctx context.Context, profile domain.VPNProfile, credential domain.Credential, hostKey ssh.HostKeyCallback, prompter sshcore.AuthPrompter) (*ssh.ClientConfig, error) {
	return sshcore.ClientConfig(ctx, profile, credential, hostKey, prompter)
}

// authMismatchHint explains "no supported methods remain": the server listed
// the methods it accepts and none of them is the one this account uses, so
// the account never got to try. allowed comes from ClientAuthContext.
// AuthMismatchHint explains authentication method mismatch for the UI.
func AuthMismatchHint(user string, allowed, partial []string, err error) string {
	if err == nil || !strings.Contains(err.Error(), "no supported methods remain") {
		return ""
	}
	contains := func(list []string, m string) bool {
		for _, a := range list {
			if a == m {
				return true
			}
		}
		return false
	}
	has := func(m string) bool { return contains(allowed, m) }
	list := strings.Join(allowed, ", ")

	// A partial success means the first factor was accepted and the server
	// wants another one — typically `AuthenticationMethods publickey,password`.
	if contains(partial, "publickey") && (has("password") || has("keyboard-interactive")) {
		return fmt.Sprintf("the server accepted the SSH key for %q but also requires a password (it then allows: %s). "+
			"Edit the account, choose \"SSH key + password\" and save the login password; "+
			"if it already is, the password was rejected", user, list)
	}
	if len(allowed) == 0 {
		return ""
	}
	switch {
	case !has("publickey") && (has("password") || has("keyboard-interactive")):
		return fmt.Sprintf("the server does not accept SSH keys for %q (it only allows: %s). "+
			"Switch this account to Password, or have the server admin add your public key and enable PubkeyAuthentication", user, list)
	case has("publickey") && !has("password") && !has("keyboard-interactive"):
		return fmt.Sprintf("the server does not accept passwords for %q (it only allows: %s). "+
			"Use an SSH key or ssh-agent account instead", user, list)
	default:
		return fmt.Sprintf("the server only allows %s for %q, which this account does not use", list, user)
	}
}
