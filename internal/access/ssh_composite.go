package access

import (
	"context"

	"tobiro/internal/domain"
)

// sshComposite routes SSH tunnel and SSH session profiles to their managers.
type sshComposite struct {
	profiles ProfileReader
	tunnel   Connector
	session  Connector
}

// NewSSHConnector combines tunnel and session backends behind one Connector.
func NewSSHConnector(profiles ProfileReader, tunnel, session Connector) Connector {
	return &sshComposite{profiles: profiles, tunnel: tunnel, session: session}
}

func (s *sshComposite) pick(profile domain.VPNProfile) Connector {
	if profile.IsSSHSession() {
		return s.session
	}
	return s.tunnel
}

func (s *sshComposite) Connect(ctx context.Context, profileID, credentialID string) (domain.VPNSession, error) {
	profile, err := s.profiles.Get(profileID)
	if err != nil {
		return domain.VPNSession{}, err
	}
	return s.pick(profile).Connect(ctx, profileID, credentialID)
}

func (s *sshComposite) Disconnect(ctx context.Context, profileID string) (domain.VPNSession, error) {
	profile, err := s.profiles.Get(profileID)
	if err != nil {
		return domain.VPNSession{}, err
	}
	return s.pick(profile).Disconnect(ctx, profileID)
}

func (s *sshComposite) RefreshStatus(ctx context.Context, profile domain.VPNProfile) {
	s.pick(profile).RefreshStatus(ctx, profile)
}

func (s *sshComposite) RefreshAll(ctx context.Context) {
	s.tunnel.RefreshAll(ctx)
	s.session.RefreshAll(ctx)
}