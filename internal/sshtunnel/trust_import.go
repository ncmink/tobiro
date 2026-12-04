package sshtunnel

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// ImportKnownHosts copies importable host-key lines from src into Tobiro's trust file dst.
//
// Reject the entire merge on ambiguous, conflicting, or restricted records.
// Only exact duplicate host+fingerprint pairs may be skipped.
var trustMu sync.Mutex

func ImportKnownHosts(src, dst string) (added int, err error) {
	trustMu.Lock()
	defer trustMu.Unlock()
	srcPath, err := expandUserSSHPath(src)
	if err != nil {
		return 0, err
	}
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", srcPath, err)
	}

	existing, err := os.ReadFile(dst)
	if err != nil && !os.IsNotExist(err) {
		return 0, err
	}
	seen := map[string]string{}

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return 0, err
	}

	var out bytes.Buffer
	if len(existing) > 0 {
		out.Write(existing)
		if !bytes.HasSuffix(existing, []byte("\n")) {
			out.WriteByte('\n')
		}
	}

	collect := func(data []byte, importing bool) error {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for lineNo := 1; scanner.Scan(); lineNo++ {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			marker, hostList, key, _, _, parseErr := ssh.ParseKnownHosts([]byte(line))
			if marker != "" || parseErr != nil || key == nil || len(hostList) == 0 {
				return fmt.Errorf("line %d: invalid or marked host record (%s); nothing imported", lineNo, marker)
			}
			fp := ssh.FingerprintSHA256(key)
			for _, h := range hostList {
				if strings.ContainsAny(h, "*?!|/\\\\") {
					return fmt.Errorf("line %d: hashed, negated or pattern host is unsupported; nothing imported", lineNo)
				}
				addr := h
				if _, _, err := net.SplitHostPort(h); err != nil {
					addr = net.JoinHostPort(h, "22")
				}
				id := strings.ToLower(knownhosts.Normalize(addr))
				if old, ok := seen[id]; ok {
					if old != fp {
						return fmt.Errorf("line %d: conflicting keys for %s; review separately, nothing imported", lineNo, id)
					}
					continue
				}
				seen[id] = fp
				if importing {
					out.WriteString(knownhosts.Line([]string{id}, key) + "\n")
					added++
				}
			}
		}
		return scanner.Err()
	}
	if err := collect(existing, false); err != nil {
		return 0, fmt.Errorf("existing trust store: %w", err)
	}
	if err := collect(raw, true); err != nil {
		return 0, err
	}
	if added == 0 {
		return 0, nil
	}

	if err := commitTrust(dst, existing, out.Bytes()); err != nil {
		return 0, err
	}
	return added, nil
}

func expandUserSSHPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".ssh", "known_hosts"), nil
	}
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}

// Called with trustMu held. Non-cooperating external editors cannot be locked;
// compare the snapshot again immediately before replacement.
func commitTrust(path string, before, after []byte) error {
	check := func() error {
		raw, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if !bytes.Equal(raw, before) {
			return errors.New("trust store changed; retry after reviewing it")
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if before != nil {
		if err := privateAtomic(path+".old", before, nil); err != nil {
			return err
		}
	}
	return privateAtomic(path, after, check)
}
func privateAtomic(path string, data []byte, check func() error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".ssh_known_hosts-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(0600); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}
