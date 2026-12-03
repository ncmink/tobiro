package sshcore

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"tobiro/internal/domain"
)

// DialTimeout bounds a single TCP dial before the SSH handshake.
const DialTimeout = 20 * time.Second

// ClientConfig turns a profile and credential into ssh.ClientConfig.
func ClientConfig(ctx context.Context, profile domain.VPNProfile, credential domain.Credential, hostKey ssh.HostKeyCallback, prompter AuthPrompter) (*ssh.ClientConfig, error) {
	user := strings.TrimSpace(profile.SSH.User)
	if user == "" {
		return nil, errors.New("this connection has no login name for the SSH server")
	}
	methods, err := AuthMethods(ctx, profile.ID, credential, prompter)
	if err != nil {
		return nil, err
	}
	kex, err := KexForPolicy(profile.SSH.Security, ssh.SupportedAlgorithms().KeyExchanges)
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            methods,
		HostKeyCallback: hostKey,
		Timeout:         DialTimeout,
		ClientVersion:   "SSH-2.0-Tobiro",
	}
	if kex != nil {
		cfg.KeyExchanges = kex
	}
	return cfg, nil
}

// AuthMethods maps an account onto SSH auth methods (one attempt per method type).
func AuthMethods(ctx context.Context, profileID string, credential domain.Credential, prompter AuthPrompter) ([]ssh.AuthMethod, error) {
	switch credential.AuthMethod {
	case domain.AuthSSHKey:
		signer, err := loadPrivateKey(credential)
		if err != nil {
			return nil, err
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	case domain.AuthSSHKeyPassword:
		signer, err := loadPrivateKey(credential)
		if err != nil {
			return nil, err
		}
		if credential.LoginPassword == "" {
			return nil, fmt.Errorf("no login password saved for %q", credential.DisplayName())
		}
		password := credential.LoginPassword
		return []ssh.AuthMethod{
			ssh.PublicKeys(signer),
			ssh.Password(password),
			ssh.KeyboardInteractive(challenge(ctx, profileID, prompter)),
		}, nil
	case domain.AuthPassword:
		if credential.Secret == "" {
			return nil, fmt.Errorf("no password saved for %q", credential.DisplayName())
		}
		password := credential.Secret
		return []ssh.AuthMethod{
			ssh.Password(password),
			ssh.KeyboardInteractive(challenge(ctx, profileID, prompter)),
		}, nil
	case domain.AuthSSHAgent, "":
		signers, err := agentSigners(ctx)
		if err != nil {
			return nil, err
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signers...)}, nil
	default:
		return nil, fmt.Errorf("%q cannot be used to authenticate an SSH connection", credential.AuthMethod)
	}
}

func agentSigners(ctx context.Context) ([]ssh.Signer, error) {
	socket := os.Getenv("SSH_AUTH_SOCK")
	if socket == "" {
		return nil, errors.New("no ssh-agent is running for this session (SSH_AUTH_SOCK is not set)")
	}
	d := net.Dialer{Timeout: DialTimeout}
	conn, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, fmt.Errorf("connect to the ssh-agent: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(DialTimeout))
	closeOnDone := context.AfterFunc(ctx, func() { _ = conn.Close() })
	signers, err := agent.NewClient(conn).Signers()
	if err != nil {
		closeOnDone()
		_ = conn.Close()
		return nil, fmt.Errorf("ask the ssh-agent for its keys: %w", err)
	}
	if len(signers) == 0 {
		closeOnDone()
		_ = conn.Close()
		return nil, errors.New("the ssh-agent holds no keys — add one with ssh-add")
	}
	return signers, nil
}

func loadPrivateKey(credential domain.Credential) (ssh.Signer, error) {
	path, err := expandHome(credential.PrivateKeyPath)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, fmt.Errorf("no private key file is set on %q", credential.DisplayName())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("private key %s does not exist", path)
		}
		return nil, fmt.Errorf("read private key %s: %w", path, err)
	}
	if credential.Secret != "" {
		return ssh.ParsePrivateKeyWithPassphrase(raw, []byte(credential.Secret))
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) {
			return nil, fmt.Errorf("private key %s has a passphrase — edit the account and save it", path)
		}
		return nil, fmt.Errorf("read private key %s: %w", path, err)
	}
	return signer, nil
}

func expandHome(path string) (string, error) {
	p := strings.TrimSpace(path)
	if !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	return filepath.Join(home, p[2:]), nil
}
