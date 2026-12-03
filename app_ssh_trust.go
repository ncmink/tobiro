package main

import (
	"context"
	"tobiro/internal/sshtunnel"
	"tobiro/internal/store"
)

// ImportSSHKnownHostsFromUser merges trusted host keys from the user's
// ~/.ssh/known_hosts into Tobiro's application-owned trust store.
func (a *App) ImportSSHKnownHostsFromUser(ctx context.Context) (int, error) {
	if err := terminalCaller(ctx); err != nil {
		return 0, err
	}
	dst, err := store.SSHKnownHostsPath()
	if err != nil {
		return 0, a.describe(err)
	}
	added, err := sshtunnel.ImportKnownHosts("", dst)
	if err != nil {
		return 0, a.describe(err)
	}
	if added > 0 {
		a.log.Info("Imported %d host key record(s) into %s", added, dst)
	}
	return added, nil
}

// SSHKnownHostsLocation reports where Tobiro stores SSH host keys.
func (a *App) SSHKnownHostsLocation() (string, error) {
	path, err := store.SSHKnownHostsPath()
	if err != nil {
		return "", a.describe(err)
	}
	return path, nil
}
