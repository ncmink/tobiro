package publish

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"tobiro/internal/domain"
	ngrokconnector "tobiro/internal/publish/ngrok"
	"tobiro/internal/security"
)

const (
	ngrokStableAfter   = 15 * time.Second
	ngrokMaxQuickDrops = 3
)

type ownedNgrok struct {
	serviceID    string
	session      *ngrokconnector.Session
	cancel       context.CancelFunc
	done         chan struct{}
	stopping     atomic.Bool
	reconnectGen uint64
	generation   uint64
	logs         *logBuffer
}

func (m *Manager) startNgrok(ctx context.Context, profile domain.PublishedServiceProfile) error {
	if security.IsEphemeralStore(m.rawSecrets) {
		return errors.New("ngrok requires the OS secure credential store — in-memory storage is not supported")
	}
	if profile.ExposureScopeAcknowledgedAt == nil {
		return errors.New("ngrok exposure scope must be acknowledged before starting")
	}
	if !m.ngrokSecrets.HasAuthtoken() {
		return errors.New("no ngrok authtoken is stored — add your account token in settings")
	}

	m.mu.Lock()
	if existing, ok := m.ngrokOwned[profile.ID]; ok && existing.session != nil && !existing.stopping.Load() {
		m.mu.Unlock()
		return fmt.Errorf("publication %q is already running", profile.Name)
	}
	gen := m.ngrokGenCounter.Add(1)
	m.mu.Unlock()

	token, err := m.ngrokSecrets.GetAuthtoken()
	if err != nil {
		return err
	}

	runCtx, cancel := context.WithCancel(ctx)
	logs := newLogBuffer(m.log, defaultLogLineCap)
	logs.protect(token)

	child := &ownedNgrok{
		serviceID:  profile.ID,
		cancel:     cancel,
		done:       make(chan struct{}),
		generation: gen,
		logs:       logs,
	}

	m.mu.Lock()
	m.ngrokOwned[profile.ID] = child
	now := time.Now()
	m.updateRuntimeLocked(profile.ID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStarting
		rt.Tunnel = domain.TunnelConnecting
		rt.Origin = domain.OriginUnknown
		rt.Public = domain.PublicUnverified
		rt.ConfirmedPublicURL = ""
		rt.StartedAt = &now
		rt.Error = ""
		rt.Detail = "connecting ngrok"
		rt.logs = logs
	})
	m.mu.Unlock()

	go m.runNgrok(runCtx, profile, child, token)
	go m.healthLoop(profile.ID)
	m.refreshHealth(ctx, profile.ID)
	return nil
}

func (m *Manager) runNgrok(ctx context.Context, profile domain.PublishedServiceProfile, child *ownedNgrok, token string) {
	defer close(child.done)

	child.logs.appendLine("connecting to ngrok")
	sess, err := ngrokconnector.Start(ctx, ngrokconnector.StartConfig{
		Profile:    profile,
		Authtoken:  token,
		AppVersion: m.appVersion,
		NewAgent:   m.ngrokAgentFactory,
		Logger:     m.log,
	})
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		child.logs.appendLine("ngrok start failed: " + m.log.Redact(err.Error()))
		m.finishNgrok(profile.ID, child, err)
		return
	}
	child.logs.appendLine("ngrok endpoint online: " + sess.PublicURL())

	m.mu.Lock()
	stale := m.ngrokOwned[profile.ID] != child || child.stopping.Load()
	if !stale {
		child.session = sess
		m.updateRuntimeLocked(profile.ID, func(rt *runtimeState) {
			rt.Process = domain.ProcessRunning
			rt.Tunnel = domain.TunnelConnected
			rt.ConfirmedPublicURL = sess.PublicURL()
			rt.Detail = "ngrok endpoint online"
		})
	}
	m.mu.Unlock()
	if stale {
		_ = sess.Stop(context.Background())
		return
	}

	onlineAt := time.Now()
	<-sess.Done()
	_ = sess.Stop(context.Background())

	m.mu.Lock()
	delete(m.ngrokOwned, profile.ID)
	auto := profile.AutoReconnect
	gen := child.reconnectGen
	stopped := child.stopping.Load()
	if stopped || time.Since(onlineAt) >= ngrokStableAfter {
		delete(m.ngrokQuickDrops, profile.ID)
	} else {
		m.ngrokQuickDrops[profile.ID]++
	}
	quickDrops := m.ngrokQuickDrops[profile.ID]
	m.mu.Unlock()

	if !stopped && quickDrops >= ngrokMaxQuickDrops {
		child.logs.appendLine("ngrok endpoint keeps dropping right after start; auto reconnect paused")
		m.mu.Lock()
		delete(m.ngrokQuickDrops, profile.ID)
		m.updateRuntimeLocked(profile.ID, func(rt *runtimeState) {
			rt.Process = domain.ProcessFailed
			rt.Tunnel = domain.TunnelFailed
			rt.ConfirmedPublicURL = ""
			rt.Error = "ngrok endpoint dropped right after starting several times — check the ngrok dashboard for duplicate or limited endpoints"
			rt.Detail = "ngrok failed"
		})
		m.mu.Unlock()
		return
	}

	child.logs.appendLine("ngrok endpoint stopped")
	m.mu.Lock()
	m.updateRuntimeLocked(profile.ID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStopped
		rt.Tunnel = domain.TunnelDisconnected
		rt.ConfirmedPublicURL = ""
		rt.Detail = "ngrok endpoint stopped"
	})
	m.mu.Unlock()

	if stopped || !auto {
		return
	}
	m.scheduleNgrokReconnect(profile, gen)
}

func (m *Manager) finishNgrok(serviceID string, child *ownedNgrok, err error) {
	child.stopping.Store(true)
	cancel := child.cancel
	if cancel != nil {
		cancel()
	}
	m.mu.Lock()
	delete(m.ngrokOwned, serviceID)
	m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
		rt.Process = domain.ProcessFailed
		rt.Tunnel = domain.TunnelFailed
		rt.ConfirmedPublicURL = ""
		rt.Error = m.log.Redact(err.Error())
		rt.Detail = "ngrok failed"
	})
	m.mu.Unlock()
}

func (m *Manager) stopNgrok(ctx context.Context, serviceID string) error {
	m.mu.Lock()
	delete(m.ngrokQuickDrops, serviceID)
	child, ok := m.ngrokOwned[serviceID]
	if !ok {
		m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
			rt.Process = domain.ProcessStopped
			rt.Tunnel = domain.TunnelDisconnected
			rt.Detail = "stopped"
		})
		m.mu.Unlock()
		return nil
	}
	child.stopping.Store(true)
	child.reconnectGen++
	if child.cancel != nil {
		child.cancel()
	}
	sess := child.session
	done := child.done
	m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStopping
		rt.Detail = "stopping ngrok"
	})
	m.mu.Unlock()

	if sess != nil {
		_ = sess.Stop(ctx)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		m.log.Warn("ngrok session for %s did not exit in time", serviceID)
	}

	m.mu.Lock()
	delete(m.ngrokOwned, serviceID)
	m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStopped
		rt.Tunnel = domain.TunnelDisconnected
		rt.Origin = domain.OriginUnknown
		rt.Public = domain.PublicUnverified
		rt.ConfirmedPublicURL = ""
		rt.Detail = "stopped"
		rt.Error = ""
	})
	m.mu.Unlock()
	return nil
}

func (m *Manager) scheduleNgrokReconnect(profile domain.PublishedServiceProfile, prevGen uint64) {
	ctx := m.appCtx
	if ctx == nil {
		ctx = context.Background()
	}
	delay := reconnectMinDelay
	for attempt := 1; attempt <= maxReconnectAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		m.mu.Lock()
		if cur, ok := m.ngrokOwned[profile.ID]; ok && cur.reconnectGen != prevGen {
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()

		m.log.Info("Reconnecting ngrok publication profile=%s attempt=%d/%d", profile.Name, attempt, maxReconnectAttempts)
		err := m.Start(ctx, profile.ID)
		if err == nil {
			return
		}
		m.log.Warn("ngrok reconnect failed profile=%s: %v", profile.Name, err)
		delay *= 2
		if delay > reconnectMaxDelay {
			delay = reconnectMaxDelay
		}
	}
}

func (m *Manager) anyNgrokActive() bool {
	for _, child := range m.ngrokOwned {
		if child != nil && !child.stopping.Load() {
			return true
		}
	}
	return false
}

func (m *Manager) ngrokRunning(serviceID string) bool {
	child, ok := m.ngrokOwned[serviceID]
	return ok && child != nil && child.session != nil && !child.stopping.Load()
}
