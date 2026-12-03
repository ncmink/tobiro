package main

import "tobiro/internal/domain"

// GetChangedHostKey returns the refused host key change for an SSH tunnel, or
// nil when its last connect was not refused for that reason.
func (a *App) GetChangedHostKey(profileID string) *domain.HostKeyChange {
	change, ok := a.tunnels.ChangedHostKey(profileID)
	if !ok {
		return nil
	}
	return &change
}

// ReplaceHostKey trusts the new key the user reviewed for this tunnel. The
// fingerprint must match the one shown in the review.
func (a *App) ReplaceHostKey(profileID, fingerprint string) error {
	return a.tunnels.ReplaceHostKey(profileID, fingerprint)
}
