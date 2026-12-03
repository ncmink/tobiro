package sshcore

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
)

// ErrLocalNoPQC means this build's SSH engine cannot offer any PQC key exchange.
var ErrLocalNoPQC = errors.New("this build of Tobiro's SSH engine offers no Post-Quantum key exchange algorithms")

// secureClassicalKexPreference is Tobiro's permitted classical KEX list (no ssh.InsecureAlgorithms).
var secureClassicalKexPreference = []string{
	ssh.KeyExchangeCurve25519,
	ssh.KeyExchangeECDHP256,
	ssh.KeyExchangeECDHP384,
	ssh.KeyExchangeECDHP521,
	ssh.KeyExchangeDH14SHA256,
}

func supportedKexSet(supported []string) map[string]struct{} {
	m := make(map[string]struct{}, len(supported))
	for _, k := range supported {
		m[k] = struct{}{}
	}
	return m
}

func filterSupported(order []string, set map[string]struct{}) []string {
	var out []string
	for _, k := range order {
		if _, ok := set[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

func localPQCSupported(supported []string) []string {
	set := supportedKexSet(supported)
	var out []string
	for _, name := range []string{domain.KexMLKEM768X25519, domain.KexSNTRUP761X25519, domain.KexSNTRUP761X25519OpenSSH} {
		if _, ok := set[name]; ok {
			out = append(out, name)
		}
	}
	return out
}

// KexForPolicy returns a nonempty enforceable list or an error.
func KexForPolicy(sec domain.SSHSecuritySettings, supported []string) ([]string, error) {
	sec = sec.Normalise()
	supportedSet := supportedKexSet(supported)
	insecure := supportedKexSet(ssh.InsecureAlgorithms().KeyExchanges)

	switch sec.Policy {
	case domain.SSHPolicyAutomatic:
		list := secureAutomaticKex(supported, supportedSet)
		if len(list) == 0 {
			return nil, errors.New("no permitted key exchange available")
		}
		return list, nil

	case domain.SSHPolicyPreferPQC:
		pqc := localPQCSupported(supported)
		classical := filterSupported(secureClassicalKexPreference, supportedSet)
		// Drop PQC duplicates from classical tail.
		pqcSet := supportedKexSet(pqc)
		var tail []string
		for _, k := range classical {
			if _, isPQC := pqcSet[k]; !isPQC {
				tail = append(tail, k)
			}
		}
		out := append(append([]string{}, pqc...), tail...)
		if len(out) == 0 {
			return nil, errors.New("no supported key exchange algorithms in this SSH engine")
		}
		return out, nil

	case domain.SSHPolicyRequirePQC:
		pqc := localPQCSupported(supported)
		if len(pqc) == 0 {
			return nil, ErrLocalNoPQC
		}
		return pqc, nil

	case domain.SSHPolicyCustom:
		if len(sec.KexAlgorithms) == 0 {
			return nil, errors.New("custom SSH security policy needs at least one key exchange algorithm")
		}
		var out []string
		for _, raw := range sec.KexAlgorithms {
			name := strings.ToLower(strings.TrimSpace(raw))
			if _, insecureAlgo := insecure[name]; insecureAlgo {
				return nil, fmt.Errorf("key exchange %q is not allowed", name)
			}
			if domain.IsRecognizedPQCKex(name) {
				if _, ok := supportedSet[name]; !ok {
					return nil, fmt.Errorf("key exchange %q is recognized but not implemented by Tobiro's SSH engine", name)
				}
			}
			if _, ok := supportedSet[name]; !ok {
				return nil, fmt.Errorf("key exchange %q is not supported by Tobiro's SSH engine", name)
			}
			out = append(out, name)
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unknown SSH security policy %q", sec.Policy)
	}
}

func secureAutomaticKex(supported []string, supportedSet map[string]struct{}) []string {
	pqc := localPQCSupported(supported)
	classical := filterSupported(secureClassicalKexPreference, supportedSet)
	pqcSet := supportedKexSet(pqc)
	var tail []string
	for _, k := range classical {
		if _, isPQC := pqcSet[k]; !isPQC {
			tail = append(tail, k)
		}
	}
	out := append(append([]string{}, pqc...), tail...)
	return out
}

// EnforceRequirePQC rejects a non-PQC negotiated kex when policy is Require.
func EnforceRequirePQC(policy domain.SSHSecurityPolicy, negotiatedKex string) error {
	if domain.NormalizeSSHSecurityPolicy(policy) != domain.SSHPolicyRequirePQC {
		return nil
	}
	if domain.ClassifyKex(negotiatedKex) != domain.SSHKexPQCHybrid {
		return errors.New(
			"connection rejected by security policy.\n\n" +
				"This SSH server does not support a compatible Post-Quantum key exchange algorithm.\n\n" +
				"Policy: Require Post-Quantum")
	}
	return nil
}
