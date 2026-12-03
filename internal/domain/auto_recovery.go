package domain

import (
	"errors"
	"fmt"
	"time"
)

// DefaultAutoRecovery is the opt-in-off baseline for every SSH tunnel profile.
func DefaultAutoRecovery() AutoRecoverySettings {
	return AutoRecoverySettings{
		Enabled:                  false,
		KeepaliveIntervalSeconds: 15,
		MaxMissedKeepalives:        3,
		InitialRetryDelaySeconds:   5,
		MaxRetryDelaySeconds:       60,
	}
}

// AutoRecoverySettings configures automatic transport repair for one SSH tunnel.
type AutoRecoverySettings struct {
	Enabled                  bool `json:"enabled"`
	KeepaliveIntervalSeconds int  `json:"keepaliveIntervalSeconds,omitempty"`
	MaxMissedKeepalives      int  `json:"maxMissedKeepalives,omitempty"`
	InitialRetryDelaySeconds int  `json:"initialRetryDelaySeconds,omitempty"`
	MaxRetryDelaySeconds     int  `json:"maxRetryDelaySeconds,omitempty"`
}

// Normalise applies defaults for fields left at zero and clamps invalid zeros
// on profiles that stored partial configuration.
func (a AutoRecoverySettings) Normalise() AutoRecoverySettings {
	def := DefaultAutoRecovery()
	if !a.Enabled {
		return def
	}
	out := a
	if out.KeepaliveIntervalSeconds <= 0 {
		out.KeepaliveIntervalSeconds = def.KeepaliveIntervalSeconds
	}
	if out.MaxMissedKeepalives <= 0 {
		out.MaxMissedKeepalives = def.MaxMissedKeepalives
	}
	if out.InitialRetryDelaySeconds <= 0 {
		out.InitialRetryDelaySeconds = def.InitialRetryDelaySeconds
	}
	if out.MaxRetryDelaySeconds <= 0 {
		out.MaxRetryDelaySeconds = def.MaxRetryDelaySeconds
	}
	if out.InitialRetryDelaySeconds > out.MaxRetryDelaySeconds {
		out.InitialRetryDelaySeconds = out.MaxRetryDelaySeconds
	}
	return out
}

// Validate rejects out-of-range numbers. Disabled settings need not be tuned.
func (a AutoRecoverySettings) Validate() error {
	if !a.Enabled {
		return nil
	}
	if a.InitialRetryDelaySeconds > 0 && a.MaxRetryDelaySeconds > 0 && a.InitialRetryDelaySeconds > a.MaxRetryDelaySeconds {
		return errors.New("initial retry delay cannot exceed maximum retry delay")
	}
	a = a.Normalise()
	if a.KeepaliveIntervalSeconds < 5 || a.KeepaliveIntervalSeconds > 300 {
		return errors.New("keepalive interval must be between 5 and 300 seconds")
	}
	if a.MaxMissedKeepalives < 1 || a.MaxMissedKeepalives > 20 {
		return errors.New("missed keepalive limit must be between 1 and 20")
	}
	if a.InitialRetryDelaySeconds < 1 || a.InitialRetryDelaySeconds > 300 {
		return errors.New("initial retry delay must be between 1 and 300 seconds")
	}
	if a.MaxRetryDelaySeconds < a.InitialRetryDelaySeconds || a.MaxRetryDelaySeconds > 600 {
		return fmt.Errorf("maximum retry delay must be between %d and 600 seconds", a.InitialRetryDelaySeconds)
	}
	return nil
}

// TunnelRecoveryStatus is runtime-only recovery progress shown in the UI.
type TunnelRecoveryStatus struct {
	Attempt            int        `json:"attempt"`
	NextRetryAt        *time.Time `json:"nextRetryAt,omitempty"`
	LastDisconnect     string     `json:"lastDisconnect,omitempty"`
	LastRecoveryAt     *time.Time `json:"lastRecoveryAt,omitempty"`
	DependencyDetail   string     `json:"dependencyDetail,omitempty"`
	BlockedReason      string     `json:"blockedReason,omitempty"`
}