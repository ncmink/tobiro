package main

import (
	"tobiro/internal/domain"
	"tobiro/internal/vpn/tailscale"
)

// ListTailscaleDevices returns machines on the tailnet for a Tailscale
// connection, in the same order as `tailscale status`. The list is empty
// unless that connection's profile is the one currently up.
func (a *App) ListTailscaleDevices(profileID string) (domain.TailscaleDevices, error) {
	p, err := a.profiles.Get(profileID)
	if err != nil {
		return domain.TailscaleDevices{}, a.describe(err)
	}
	if p.Provider != domain.ProviderTailscale {
		return domain.TailscaleDevices{}, nil
	}
	adapter, err := a.registry.Get(domain.ProviderTailscale)
	if err != nil {
		return domain.TailscaleDevices{Detail: err.Error()}, nil
	}
	ts, ok := adapter.(*tailscale.Provider)
	if !ok {
		return domain.TailscaleDevices{}, nil
	}
	return ts.Devices(a.ctx, p)
}
