package sshtunnel

import (
	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/sshcore"
)

func securityFromNegotiated(policy domain.SSHSecurityPolicy, algos ssh.NegotiatedAlgorithms) domain.SSHConnectionSecurity {
	return sshcore.SecurityFromNegotiated(policy, algos)
}

func securityFailed(policy domain.SSHSecurityPolicy, status domain.SSHKexStatus, err error) domain.SSHConnectionSecurity {
	return sshcore.SecurityFailed(policy, status, err)
}

func wrapKexNegotiationError(policy domain.SSHSecurityPolicy, err error) error {
	return wrapKexPolicyErr(policy, err)
}

func algorithmsEqual(a, b ssh.NegotiatedAlgorithms) bool {
	return sshcore.AlgorithmsEqual(a, b)
}

func negotiatedFromClient(client *ssh.Client) (ssh.NegotiatedAlgorithms, bool) {
	return sshcore.NegotiatedFromClient(client)
}

func implicitMACLabel(cipher, mac string) string {
	return sshcore.ImplicitMACLabel(cipher, mac)
}