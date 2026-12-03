package sshtunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/store"
)

// verifier decides whether the server that answered is the one we meant to
// reach.
//
// The whole point of an SSH tunnel here is that it carries Kubernetes
// credentials into a customer network, so this is the security boundary of the
// feature. There is deliberately no way to turn it off: ssh.InsecureIgnoreHostKey
// appears nowhere in this package, and no profile field can reach it.
type verifier struct {
	// path is Tobiro's application-owned trust file.
	path string

	profileID string
	prompter  Prompter
	log       *logging.Logger

	// ctx is the connect call's context, so a prompt cannot outlive the attempt
	// that raised it.
	ctx context.Context

	handshake *handshakeGuard

	// onChanged records a refused key change so the UI can offer a review.
	onChanged func(change domain.HostKeyChange, key ssh.PublicKey)

	mu sync.Mutex
}

// SetHandshakeGuard ties host-key prompts to the dial watchdog so waiting on
// the user does not count against the handshake budget.
func (v *verifier) SetHandshakeGuard(g *handshakeGuard) { v.handshake = g }

// SetOnChanged records refused host-key changes for the review UI.
func (v *verifier) SetOnChanged(fn func(domain.HostKeyChange, ssh.PublicKey)) {
	v.onChanged = fn
}

// NewVerifier builds mandatory host-key verification for SSH connections.
func NewVerifier(ctx context.Context, profileID, knownHosts string, prompter Prompter, log *logging.Logger) *verifier {
	if knownHosts == "" {
		knownHosts = defaultKnownHostsPath()
	}
	return &verifier{
		path:      knownHosts,
		profileID: profileID,
		prompter:  prompter,
		log:       log,
		ctx:       ctx,
	}
}

func defaultKnownHostsPath() string {
	path, err := store.SSHKnownHostsPath()
	if err != nil {
		return ""
	}
	return path
}

// HostKeyCallback returns the ssh.HostKeyCallback for the dialler.
func (v *verifier) HostKeyCallback() ssh.HostKeyCallback { return v.callback }

// callback is the ssh.HostKeyCallback handed to the dialler.
func (v *verifier) callback(hostname string, remote net.Addr, key ssh.PublicKey) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	check, err := v.load()
	if err != nil {
		return err
	}

	if check != nil {
		err = check(hostname, remote, key)
		if err == nil {
			return nil
		}

		// Anything that is not a plain "no entry for this host" — a revoked
		// key, an unreadable file — is a refusal, not a question.
		var keyErr *knownhosts.KeyError
		if !errors.As(err, &keyErr) {
			return err
		}
		if len(keyErr.Want) > 0 {
			// The host is known and answered with a different key. This is
			// either a rebuilt server or someone standing in the middle, and
			// nothing available here can tell those apart — so it is refused
			// rather than turned into a prompt the user learns to click through.
			if v.onChanged != nil {
				v.onChanged(v.change(hostname, key, keyErr.Want), key)
			}
			return failf(FailHostKeyChanged,
				"the host key for %s has changed since it was last accepted (%s). "+
					"Verify the fingerprint independently and review the changed key in Tobiro (%s)",
				hostname, ssh.FingerprintSHA256(key), v.path)
		}
	}

	return v.accept(hostname, remote, key)
}

func (v *verifier) change(hostname string, key ssh.PublicKey, want []knownhosts.KnownKey) domain.HostKeyChange {
	change := domain.HostKeyChange{
		SessionID: domain.SSHAttemptFrom(v.ctx).SessionID, Generation: domain.SSHAttemptFrom(v.ctx).Generation,
		ProfileID:   v.profileID,
		Host:        hostname,
		Algorithm:   key.Type(),
		Fingerprint: ssh.FingerprintSHA256(key),
		KnownHosts:  v.path,
	}
	for _, w := range want {
		if w.Filename != v.path {
			continue
		}
		change.Previous = append(change.Previous, domain.RecordedHostKey{
			Algorithm:   w.Key.Type(),
			Fingerprint: ssh.FingerprintSHA256(w.Key),
			Line:        w.Line,
		})
	}
	return change
}

// load builds the check from known_hosts, treating a missing file as "nothing
// has been accepted yet" rather than as a failure.
func (v *verifier) load() (ssh.HostKeyCallback, error) {
	if v.path == "" {
		return nil, nil
	}
	check, err := knownhosts.New(v.path)
	if err == nil {
		return check, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return nil, fmt.Errorf("read %s: %w", v.path, err)
}

// accept asks the user about a host nobody on this machine has met, and records
// the answer so they are only asked once.
func (v *verifier) accept(hostname string, remote net.Addr, key ssh.PublicKey) error {
	if v.prompter == nil {
		return fmt.Errorf(
			"%s is not in %s and there is no window to confirm it in", hostname, v.path)
	}

	if v.handshake != nil {
		v.handshake.pause()
		defer v.handshake.arm()
	}

	confirmed, err := v.prompter.ConfirmHostKey(v.ctx, domain.HostKeyRequest{
		ProfileID:   v.profileID,
		Host:        hostname,
		Algorithm:   key.Type(),
		Fingerprint: ssh.FingerprintSHA256(key),
		KnownHosts:  v.path,
	})
	if err != nil {
		return err
	}
	if !confirmed {
		return failf(FailHostKeyUnknown, "the host key for %s was not accepted", hostname)
	}

	trustMu.Lock()
	defer trustMu.Unlock()
	if err := v.ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(v.path), 0700); err != nil {
		return err
	}
	before, err := os.ReadFile(v.path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// Another attempt or import may have established trust while approval was open.
	check, err := v.load()
	if err != nil {
		return err
	}
	if check != nil {
		err = check(hostname, remote, key)
		if err == nil {
			return nil
		}
		var ke *knownhosts.KeyError
		if !errors.As(err, &ke) || len(ke.Want) > 0 {
			return errors.New("trust changed during approval; reconnect and review")
		}
	}
	line := knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key) + "\n"
	if len(before) > 0 && before[len(before)-1] != '\n' {
		line = "\n" + line
	}
	return commitTrust(v.path, before, append(append([]byte(nil), before...), line...))
}

// ensureTrailingNewline stops a new entry being glued onto a final line that
// was written without one, which would silently corrupt both.
func ensureTrailingNewline(file *os.File) error {
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}
	last := make([]byte, 1)
	if _, err := file.ReadAt(last, info.Size()-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	_, err = file.WriteString("\n")
	return err
}
