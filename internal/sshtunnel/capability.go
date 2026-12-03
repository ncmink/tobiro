package sshtunnel

import (
	"runtime/debug"
	"sync"

	"golang.org/x/crypto/ssh"

	"tobiro/internal/domain"
)

// EngineCapabilities describes what this process's SSH engine can offer.
type EngineCapabilities struct {
	EngineName    string   `json:"engineName"`
	EngineVersion string   `json:"engineVersion"`
	SupportedKex  []string `json:"supportedKex"`
	PQCAvailable  []string `json:"pqcAvailable"`
	PreferredPQC  string   `json:"preferredPqc"`
	FIPSOnly      bool     `json:"fipsOnly"`
}

var (
	capOnce sync.Once
	caps    EngineCapabilities
)

// EngineCapabilities reports local SSH algorithm support (cached).
func LocalEngineCapabilities() EngineCapabilities {
	capOnce.Do(func() {
		supported := ssh.SupportedAlgorithms().KeyExchanges
		caps = EngineCapabilities{
			EngineName:    "Go x/crypto/ssh",
			EngineVersion: engineVersion(),
			SupportedKex:  append([]string(nil), supported...),
			PQCAvailable:  localPQCSupported(supported),
			PreferredPQC:  domain.KexMLKEM768X25519,
		}
		caps.FIPSOnly = len(caps.PQCAvailable) == 0 && len(supported) > 0
	})
	return caps
}

func engineVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, d := range info.Deps {
			if d.Path == "golang.org/x/crypto" {
				return d.Version
			}
		}
	}
	return ""
}