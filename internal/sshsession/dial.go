package sshsession

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
	"tobiro/internal/sshcore"
	"tobiro/internal/sshtunnel"
)

type dialConnFunc func(ctx context.Context) (net.Conn, string, error)

func dialClient(
	ctx context.Context,
	profile domain.VPNProfile,
	config *ssh.ClientConfig,
	dial dialConnFunc,
	onSecurity func(domain.SSHConnectionSecurity),
) (*ssh.Client, error) {
	policy := profile.SSH.Security.Policy
	if onSecurity != nil {
		onSecurity(domain.NegotiatingSecurity(policy))
	}
	conn, address, err := dial(ctx)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	// Jump channels may not implement deadlines; the context watcher above
	// also closes the operation's own channel, never the jump transport.
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
		defer conn.SetDeadline(time.Time{})
	}

	configCopy := *config
	// Scope evidence to this transport. A host-key algorithm by itself is
	// not evidence that the trust callback accepted the presented key.
	var verified atomic.Pointer[string]
	if verify := config.HostKeyCallback; verify != nil {
		configCopy.HostKeyCallback = func(host string, remote net.Addr, key ssh.PublicKey) error {
			if err := verify(host, remote, key); err != nil {
				return err
			}
			fp := ssh.FingerprintSHA256(key)
			verified.CompareAndSwap(nil, &fp)
			return nil
		}
	}
	report := func(sec domain.SSHConnectionSecurity, authenticated bool) {
		if onSecurity == nil {
			return
		}
		if fp := verified.Load(); fp != nil {
			sec.VerifiedHostFingerprint = *fp
		}
		sec.RemoteEndpoint = address
		sec.ClientAuthenticated = authenticated
		onSecurity(sec)
	}
	var allowed, partial []string
	configCopy.AuthCallback = func(c *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
		allowed = c.AllowedMethods
		partial = c.PartialSuccessMethods
		return nil, nil
	}

	sshConn, channels, requests, err := ssh.NewClientConn(conn, address, &configCopy)
	if err != nil {
		_ = conn.Close()
		var ne *ssh.AlgorithmNegotiationError
		if errors.As(err, &ne) && ne.What == "key exchange" {
			wrapped := sshcore.WrapKexNegotiationError(policy, err)
			report(sshcore.SecurityFailed(policy, domain.SSHKexPolicyRejected, wrapped), false)
			return nil, wrapped
		}
		report(domain.SSHConnectionSecurity{Policy: policy, Status: domain.SSHKexUnknown}, false)
		if hint := sshtunnel.AuthMismatchHint(config.User, allowed, partial, err); hint != "" {
			return nil, fmt.Errorf("authenticate to %s: %s", address, hint)
		}
		return nil, fmt.Errorf("authenticate to %s: %w", address, err)
	}
	client := ssh.NewClient(sshConn, channels, requests)
	algos, ok := sshcore.NegotiatedFromClient(client)
	if !ok {
		if err := sshcore.EnforceRequirePQC(policy, ""); err != nil {
			_ = client.Close()
			report(sshcore.SecurityFailed(policy, domain.SSHKexPolicyRejected, err), true)
			return nil, err
		}
		report(domain.SSHConnectionSecurity{Policy: policy, Status: domain.SSHKexUnknown}, true)
		return client, nil
	}
	if err := sshcore.EnforceRequirePQC(policy, algos.KeyExchange); err != nil {
		_ = client.Close()
		report(sshcore.SecurityFailed(policy, domain.SSHKexPolicyRejected, err), true)
		return nil, err
	}
	report(sshcore.SecurityFromNegotiated(policy, algos), true)
	return client, nil
}

func startPTY(ctx context.Context, client *ssh.Client, cols, rows int) (*ptyStream, error) {
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		_ = sess.Close()
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	if err := sess.Shell(); err != nil {
		_ = sess.Close()
		return nil, err
	}
	return &ptyStream{sess: sess, stdin: stdin, stdout: stdout}, nil
}

type ptyStream struct {
	sess   *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader
}

func (p *ptyStream) Read(b []byte) (int, error) {
	return p.stdout.Read(b)
}

func (p *ptyStream) Write(b []byte) (int, error) {
	return p.stdin.Write(b)
}

func (p *ptyStream) Close() error {
	_ = p.stdin.Close()
	return p.sess.Close()
}

func (p *ptyStream) WindowChange(cols, rows int) error {
	return p.sess.WindowChange(rows, cols)
}
