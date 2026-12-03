package main

import (
	"context"
	"tobiro/internal/domain"
)

// GetChangedHostKey returns the refused host key change for an SSH connection, or
// nil when its last connect was not refused for that reason.
func (a *App) GetChangedHostKey(profileID string) *domain.HostKeyChange {
	profile, err := a.profiles.Get(profileID)
	if err != nil {
		return nil
	}
	if profile.IsSSHSession() {
		change, ok := a.sshSessions.ChangedHostKey(profileID)
		if !ok {
			return nil
		}
		return &change
	}
	change, ok := a.tunnels.ChangedHostKey(profileID)
	if !ok {
		return nil
	}
	return &change
}

// ReplaceHostKey trusts the new key the user reviewed. The fingerprint must match the one shown in the review.
func (a *App) ReplaceHostKey(ctx context.Context, profileID, fingerprint, sessionID string, generation uint64) error {
	if err := terminalCaller(ctx); err != nil {
		return err
	}
	profile, err := a.profiles.Get(profileID)
	if err != nil {
		return a.describe(err)
	}
	if profile.IsSSHSession() {
		return a.sshSessions.ReplaceHostKey(profileID, fingerprint, sessionID, generation)
	}
	return a.tunnels.ReplaceHostKey(profileID, fingerprint, sessionID, generation)
}
