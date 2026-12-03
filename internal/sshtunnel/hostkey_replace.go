package sshtunnel

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"tobiro/internal/domain"
)

type pendingHostKey struct {
	change domain.HostKeyChange
	key    ssh.PublicKey
}

func (m *Manager) recordHostKeyChange(change domain.HostKeyChange, key ssh.PublicKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.changedKeys[change.ProfileID] = pendingHostKey{change: change, key: key}
}

func (m *Manager) forgetHostKeyChange(profileID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.changedKeys, profileID)
}

// ChangedHostKey reports the key change that refused this profile's last
// connect, if there is one waiting for review.
func (m *Manager) ChangedHostKey(profileID string) (domain.HostKeyChange, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending, ok := m.changedKeys[profileID]
	return pending.change, ok
}

// ReplaceHostKey removes the known_hosts lines that no longer match and
// records the key the user reviewed.
//
// fingerprint must be the one shown in the review: if the server has since
// presented something else, nothing is written and the user has to look again.
// The previous file is kept as known_hosts.old, the name ssh-keygen -R uses.
func (m *Manager) ReplaceHostKey(profileID, fingerprint string) error {
	m.mu.Lock()
	pending, ok := m.changedKeys[profileID]
	m.mu.Unlock()
	if !ok {
		return errors.New("there is no changed host key waiting for review on this connection; connect again to see it")
	}
	if strings.TrimSpace(fingerprint) != pending.change.Fingerprint {
		return errors.New("the fingerprint you reviewed is no longer the one this server presented; connect again and review the new one")
	}

	change := pending.change
	if err := replaceKnownHost(change, pending.key); err != nil {
		return err
	}

	m.forgetHostKeyChange(profileID)
	previous := make([]string, 0, len(change.Previous))
	for _, p := range change.Previous {
		previous = append(previous, p.Fingerprint)
	}
	m.log.Warn("Replaced the host key for %s in %s: %s → %s (backup %s.old)",
		change.Host, change.KnownHosts, strings.Join(previous, ", "), change.Fingerprint, change.KnownHosts)
	return nil
}

func replaceKnownHost(change domain.HostKeyChange, key ssh.PublicKey) error {
	path := change.KnownHosts
	if path == "" {
		return errors.New("no known_hosts location for this user")
	}
	if len(change.Previous) == 0 {
		return fmt.Errorf("the old entry for %s is not in %s; remove it by hand", change.Host, path)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}

	drop := make(map[int]string, len(change.Previous))
	for _, p := range change.Previous {
		drop[p.Line] = p.Fingerprint
	}

	var out bytes.Buffer
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	removed := 0
	for scanner.Scan() {
		line++
		text := scanner.Text()
		if want, ok := drop[line]; ok {
			// The file may have been edited since the refusal; only a line that
			// still holds the exact key that was reported is removed.
			if lineHasKey(text, want) {
				removed++
				continue
			}
			return fmt.Errorf("%s changed since the connection was refused; connect again and review the key", path)
		}
		out.WriteString(text)
		out.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if removed != len(drop) {
		return fmt.Errorf("%s changed since the connection was refused; connect again and review the key", path)
	}

	out.WriteString(knownhosts.Line([]string{knownhosts.Normalize(change.Host)}, key))
	out.WriteByte('\n')

	if err := os.WriteFile(path+".old", raw, info.Mode().Perm()); err != nil {
		return fmt.Errorf("back up %s: %w", path, err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".known_hosts-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(out.Bytes()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func lineHasKey(line, fingerprint string) bool {
	_, _, key, _, _, err := ssh.ParseKnownHosts([]byte(line))
	if err != nil || key == nil {
		return false
	}
	return ssh.FingerprintSHA256(key) == fingerprint
}
