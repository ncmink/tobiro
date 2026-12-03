package sshtunnel

import (
	"tobiro/internal/domain"
	"tobiro/internal/sshcore"
)

// ErrLocalNoPQC re-exports the shared SSH core error for tests.
var ErrLocalNoPQC = sshcore.ErrLocalNoPQC

func kexForPolicy(sec domain.SSHSecuritySettings, supported []string) ([]string, error) {
	return sshcore.KexForPolicy(sec, supported)
}

func enforceRequirePQC(policy domain.SSHSecurityPolicy, negotiatedKex string) error {
	return sshcore.EnforceRequirePQC(policy, negotiatedKex)
}

func failRequirePolicy(err error) error {
	if err == nil {
		return nil
	}
	return fail(FailPolicy, err)
}

func wrapKexPolicyErr(policy domain.SSHSecurityPolicy, err error) error {
	wrapped := sshcore.WrapKexNegotiationError(policy, err)
	if wrapped == err {
		return err
	}
	return fail(FailPolicy, wrapped)
}
