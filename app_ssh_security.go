package main

import "tobiro/internal/sshtunnel"

// SSHCapabilitiesView describes local SSH engine support for the UI.
type SSHCapabilitiesView struct {
	EngineName    string   `json:"engineName"`
	EngineVersion string   `json:"engineVersion"`
	SupportedKex  []string `json:"supportedKex"`
	PQCAvailable  []string `json:"pqcAvailable"`
	PreferredPQC  string   `json:"preferredPqc"`
	FIPSOnly      bool     `json:"fipsOnly"`
}

// GetSSHCapabilities reports what key-exchange algorithms Tobiro can offer.
func (a *App) GetSSHCapabilities() SSHCapabilitiesView {
	caps := sshtunnel.LocalEngineCapabilities()
	return SSHCapabilitiesView{
		EngineName:    caps.EngineName,
		EngineVersion: caps.EngineVersion,
		SupportedKex:  caps.SupportedKex,
		PQCAvailable:  caps.PQCAvailable,
		PreferredPQC:  caps.PreferredPQC,
		FIPSOnly:      caps.FIPSOnly,
	}
}