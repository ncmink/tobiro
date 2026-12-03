package sshcore

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
)

// SecurityFromNegotiated builds runtime metadata after a successful handshake.
func SecurityFromNegotiated(policy domain.SSHSecurityPolicy, algos ssh.NegotiatedAlgorithms) domain.SSHConnectionSecurity {
	now := time.Now()
	sec := domain.SSHConnectionSecurity{
		Policy:               domain.NormalizeSSHSecurityPolicy(policy),
		KeyExchange:          algos.KeyExchange,
		HostKeyAlgorithm:     algos.HostKey,
		CipherClientToServer: algos.Write.Cipher,
		CipherServerToClient: algos.Read.Cipher,
		MACClientToServer:    algos.Write.MAC,
		MACServerToClient:    algos.Read.MAC,
		NegotiatedAt:         &now,
		Status:               domain.ClassifyKex(algos.KeyExchange),
	}
	return sec
}

// SecurityFailed builds runtime metadata when negotiation or policy fails.
func SecurityFailed(policy domain.SSHSecurityPolicy, status domain.SSHKexStatus, err error) domain.SSHConnectionSecurity {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return domain.SSHConnectionSecurity{
		Policy: domain.NormalizeSSHSecurityPolicy(policy),
		Status: status,
		Error:  msg,
	}
}

// WrapKexNegotiationError maps algorithm negotiation failures to user-facing errors.
func WrapKexNegotiationError(policy domain.SSHSecurityPolicy, err error) error {
	var ne *ssh.AlgorithmNegotiationError
	if !errors.As(err, &ne) || ne.What != "key exchange" {
		return err
	}
	if domain.NormalizeSSHSecurityPolicy(policy) == domain.SSHPolicyRequirePQC {
		return errors.New(
			"connection rejected by security policy.\n\n" +
				"This SSH server does not support a compatible Post-Quantum key exchange algorithm.\n\n" +
				"Policy: Require Post-Quantum")
	}
	return fmt.Errorf(
		"no mutually supported key exchange algorithm (we offered: %v, server offered: %v)",
		ne.SupportedAlgorithms, ne.RequestedAlgorithms)
}

// AlgorithmsEqual reports whether two negotiated snapshots match.
func AlgorithmsEqual(a, b ssh.NegotiatedAlgorithms) bool {
	return a.KeyExchange == b.KeyExchange &&
		a.HostKey == b.HostKey &&
		a.Read.Cipher == b.Read.Cipher &&
		a.Write.Cipher == b.Write.Cipher &&
		a.Read.MAC == b.Read.MAC &&
		a.Write.MAC == b.Write.MAC
}

// NegotiatedFromClient reads negotiated algorithms from a live client.
func NegotiatedFromClient(client *ssh.Client) (ssh.NegotiatedAlgorithms, bool) {
	if client == nil {
		return ssh.NegotiatedAlgorithms{}, false
	}
	conn := client.Conn
	meta, ok := conn.(ssh.AlgorithmsConnMetadata)
	if !ok {
		return ssh.NegotiatedAlgorithms{}, false
	}
	return meta.Algorithms(), true
}

// ImplicitMACLabel formats AEAD ciphers for display.
func ImplicitMACLabel(cipher, mac string) string {
	if mac != "" {
		return mac
	}
	if strings.Contains(cipher, "gcm@") || strings.Contains(cipher, "chacha20-poly1305") {
		return "(AEAD, implicit)"
	}
	return ""
}