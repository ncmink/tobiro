package sshtunnel

import "tobiro/internal/sshcore"

type EngineCapabilities = sshcore.EngineCapabilities

func LocalEngineCapabilities() EngineCapabilities {
	return sshcore.LocalEngineCapabilities()
}