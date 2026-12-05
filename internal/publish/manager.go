package publish

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/publish/cloudflare"
	ngrokconnector "tobiro/internal/publish/ngrok"
	"tobiro/internal/security"
)

const (
	maxReconnectAttempts = 5
	reconnectMinDelay    = 2 * time.Second
	reconnectMaxDelay    = 30 * time.Second
	healthInterval       = 3 * time.Second
)

// Manager owns in-memory publication runtime and connector children.
type Manager struct {
	profiles          *ProfileService
	secrets           *TunnelSecrets
	ngrokSecrets      *NgrokSecrets
	rawSecrets        security.SecureCredentialStore
	log               *logging.Logger
	appVersion        string
	ngrokAgentFactory ngrokconnector.AgentFactory

	mu sync.Mutex
	// runtimes keyed by published service id
	runtimes map[string]*runtimeState
	// owned cloudflared children — at most one per service id in MVP
	owned           map[string]*ownedProcess
	ngrokOwned      map[string]*ownedNgrok
	ngrokGenCounter atomic.Uint64
	ngrokQuickDrops map[string]int

	appCtx context.Context
}

type runtimeState struct {
	domain.PublicationRuntime
	logs *logBuffer
}

type ownedProcess struct {
	serviceID    string
	tunnelID     string
	executable   string
	cmd          *exec.Cmd
	cancel       context.CancelFunc
	done         chan struct{}
	tokenCleanup func()
	stopping     atomic.Bool
	reconnectGen uint64
	logs         *logBuffer
}

// NewManager wires publication services. Call Recover on startup and Shutdown on exit.
func NewManager(profiles *ProfileService, secrets security.SecureCredentialStore, appVersion string, log *logging.Logger) *Manager {
	return &Manager{
		profiles:        profiles,
		secrets:         NewTunnelSecrets(secrets, log),
		ngrokSecrets:    NewNgrokSecrets(secrets, log),
		rawSecrets:      secrets,
		appVersion:      appVersion,
		log:             log,
		runtimes:        make(map[string]*runtimeState),
		owned:           make(map[string]*ownedProcess),
		ngrokOwned:      make(map[string]*ownedNgrok),
		ngrokQuickDrops: make(map[string]int),
	}
}

// SetNgrokAgentFactory overrides ngrok agent construction (tests only).
func (m *Manager) SetNgrokAgentFactory(factory ngrokconnector.AgentFactory) {
	m.ngrokAgentFactory = factory
}

// BindAppContext supplies the application context used for background health loops.
func (m *Manager) BindAppContext(ctx context.Context) {
	m.mu.Lock()
	m.appCtx = ctx
	m.mu.Unlock()
}

// Recover clears stale token files and resets runtime to disconnected.
func (m *Manager) Recover() error {
	if err := cloudflare.RecoverStaleTokenFiles(); err != nil {
		m.log.Warn("Could not recover stale tunnel token files: %v", err)
	}
	for _, p := range m.profiles.List() {
		m.setRuntime(p.ID, freshRuntime(p.ID, m.log))
	}
	return nil
}

func freshRuntime(serviceID string, log *logging.Logger) *runtimeState {
	return &runtimeState{
		PublicationRuntime: domain.PublicationRuntime{
			ServiceID: serviceID,
			Process:   domain.ProcessStopped,
			Tunnel:    domain.TunnelDisconnected,
			Origin:    domain.OriginUnknown,
			Public:    domain.PublicUnverified,
		},
		logs: newLogBuffer(log, defaultLogLineCap),
	}
}

// DetectCloudflared reports the installed connector binary.
func (m *Manager) DetectCloudflared(ctx context.Context, override string) (cloudflare.ClientInfo, error) {
	return cloudflare.Detect(ctx, override)
}

// SetTunnelToken stores a connector token for a profile.
func (m *Manager) SetTunnelToken(serviceID, token string) error {
	p, err := m.profiles.Get(serviceID)
	if err != nil {
		return err
	}
	return m.secrets.SetTunnelToken(p.SecretRef, token)
}

// Status returns profile + runtime snapshot.
func (m *Manager) Status(serviceID string) (domain.PublicationStatusView, error) {
	p, err := m.profiles.Get(serviceID)
	if err != nil {
		return domain.PublicationStatusView{}, err
	}
	rt := m.runtime(serviceID)
	view := domain.PublicationStatusView{
		Profile: p,
		Runtime: rt.PublicationRuntime,
		LogTail: rt.logs.snapshot(),
	}
	return view, nil
}

// Start launches the connector after validating consent and token presence.
func (m *Manager) Start(ctx context.Context, serviceID string) error {
	profile, err := m.profiles.Get(serviceID)
	if err != nil {
		return err
	}
	if profile.PublicationAcknowledgedAt == nil {
		return errors.New("publication risk must be acknowledged before starting")
	}
	if profile.ConsentConfigRevision != profile.ConfigRevision {
		return errors.New("publication consent is outdated after a configuration change — acknowledge again before starting")
	}
	switch profile.Provider {
	case domain.PublishProviderNgrok:
		return m.startNgrok(ctx, profile)
	case domain.PublishProviderCloudflare, "":
		// continue below
	default:
		return fmt.Errorf("unknown publish provider %q", profile.Provider)
	}
	if profile.TunnelRoutesAcknowledgedAt == nil {
		return errors.New("imported tunnel route exposure must be acknowledged before starting")
	}
	if !m.secrets.HasTunnelToken(profile.SecretRef) {
		return errors.New("no tunnel token is stored for this publication")
	}

	m.mu.Lock()
	if existing, ok := m.owned[serviceID]; ok && existing.cmd != nil && !existing.stopping.Load() {
		m.mu.Unlock()
		return fmt.Errorf("publication %q is already running", profile.Name)
	}
	if err := m.ensureTunnelExclusive(profile.TunnelID, serviceID); err != nil {
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()

	info, err := cloudflare.Detect(ctx, profile.CloudflaredPath)
	if err != nil {
		return err
	}
	if err := cloudflare.ValidateAuthMode(ctx, info.Path, profile.AuthMode); err != nil {
		return err
	}

	return m.startLocked(ctx, profile, info.Path)
}

func (m *Manager) ensureTunnelExclusive(tunnelID, serviceID string) error {
	for id, child := range m.owned {
		if child.tunnelID == tunnelID && id != serviceID && child.cmd != nil && !child.stopping.Load() {
			return fmt.Errorf("cloudflare tunnel %s is already active for another publication", tunnelID)
		}
	}
	return nil
}

func (m *Manager) startLocked(ctx context.Context, profile domain.PublishedServiceProfile, executable string) error {
	token, err := m.secrets.GetTunnelToken(profile.SecretRef)
	if err != nil {
		return err
	}
	tokenPath, cleanup, err := cloudflare.WriteTokenFile(profile.ID, token)
	if err != nil {
		return err
	}

	args, err := cloudflare.RunArgs(ctx, profile, tokenPath)
	if err != nil {
		cleanup()
		return err
	}

	runCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(runCtx, executable, args...)
	cmd.Env = os.Environ()

	logs := newLogBuffer(m.log, defaultLogLineCap)
	logs.protect(token)

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	child := &ownedProcess{
		serviceID:    profile.ID,
		tunnelID:     profile.TunnelID,
		executable:   executable,
		cmd:          cmd,
		cancel:       cancel,
		done:         make(chan struct{}),
		tokenCleanup: cleanup,
		logs:         logs,
	}

	m.mu.Lock()
	m.owned[profile.ID] = child
	now := time.Now()
	m.updateRuntimeLocked(profile.ID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStarting
		rt.Tunnel = domain.TunnelConnecting
		rt.Origin = domain.OriginUnknown
		rt.Public = domain.PublicUnverified
		rt.StartedAt = &now
		rt.Error = ""
		rt.Detail = "starting cloudflared"
		rt.logs = logs
	})
	m.mu.Unlock()

	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		m.finishChild(profile.ID, child, err)
		return fmt.Errorf("start cloudflared: %w", err)
	}

	m.mu.Lock()
	m.updateRuntimeLocked(profile.ID, func(rt *runtimeState) {
		rt.Process = domain.ProcessRunning
	})
	m.mu.Unlock()

	go m.pipeLogs(stdout, logs)
	go m.pipeLogs(stderr, logs)
	go m.watchProcess(profile, child)
	go m.healthLoop(profile.ID)
	m.refreshHealth(ctx, profile.ID)

	return nil
}

func (m *Manager) pipeLogs(r io.Reader, logs *logBuffer) {
	if r == nil {
		return
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 64*1024)
	for sc.Scan() {
		logs.appendLine(sc.Text())
	}
}

func (m *Manager) watchProcess(profile domain.PublishedServiceProfile, child *ownedProcess) {
	defer close(child.done)

	err := child.cmd.Wait()
	child.stopping.Store(true)
	child.tokenCleanup()

	m.mu.Lock()
	delete(m.owned, profile.ID)
	stopped := child.stopping.Load()
	auto := profile.AutoReconnect
	gen := child.reconnectGen
	m.mu.Unlock()

	exitErr := ""
	if err != nil {
		exitErr = m.log.Redact(err.Error())
	}

	m.mu.Lock()
	m.updateRuntimeLocked(profile.ID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStopped
		rt.Tunnel = domain.TunnelDisconnected
		if exitErr != "" {
			rt.Error = exitErr
			rt.Process = domain.ProcessFailed
			rt.Tunnel = domain.TunnelFailed
		}
		rt.Detail = "cloudflared exited"
	})
	m.mu.Unlock()

	if stopped || !auto {
		return
	}
	m.scheduleReconnect(profile, gen)
}

func (m *Manager) scheduleReconnect(profile domain.PublishedServiceProfile, prevGen uint64) {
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
		if cur, ok := m.owned[profile.ID]; ok && cur.reconnectGen != prevGen {
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()

		m.log.Info("Reconnecting publication profile=%s attempt=%d/%d", profile.Name, attempt, maxReconnectAttempts)
		err := m.Start(ctx, profile.ID)
		if err == nil {
			return
		}
		m.log.Warn("Reconnect failed profile=%s: %v", profile.Name, err)
		delay *= 2
		if delay > reconnectMaxDelay {
			delay = reconnectMaxDelay
		}
	}
}

// Stop tears down the owned connector and cancels pending reconnect attempts.
func (m *Manager) Stop(ctx context.Context, serviceID string) error {
	profile, err := m.profiles.Get(serviceID)
	if err != nil {
		return err
	}
	if profile.Provider == domain.PublishProviderNgrok {
		return m.stopNgrok(ctx, serviceID)
	}
	_ = ctx
	m.mu.Lock()
	child, ok := m.owned[serviceID]
	if !ok || child.cmd == nil {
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
	m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStopping
		rt.Detail = "stopping cloudflared"
	})
	cancel := child.cancel
	done := child.done
	m.mu.Unlock()

	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		if child.cmd.Process != nil {
			_ = child.cmd.Process.Kill()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			m.log.Warn("cloudflared for %s did not exit after kill; continuing", serviceID)
		}
	}

	m.mu.Lock()
	m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
		rt.Process = domain.ProcessStopped
		rt.Tunnel = domain.TunnelDisconnected
		rt.Origin = domain.OriginUnknown
		rt.Public = domain.PublicUnverified
		rt.Detail = "stopped"
		rt.Error = ""
	})
	m.mu.Unlock()
	return nil
}

// Restart stops then starts when consent and token are present.
func (m *Manager) Restart(ctx context.Context, serviceID string) error {
	if err := m.Stop(ctx, serviceID); err != nil {
		return err
	}
	return m.Start(ctx, serviceID)
}

// Shutdown stops every owned connector.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.owned)+len(m.ngrokOwned))
	for id := range m.owned {
		ids = append(ids, id)
	}
	for id := range m.ngrokOwned {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_ = m.Stop(context.Background(), id)
	}
}

func (m *Manager) finishChild(serviceID string, child *ownedProcess, err error) {
	child.stopping.Store(true)
	if child.tokenCleanup != nil {
		child.tokenCleanup()
	}
	m.mu.Lock()
	delete(m.owned, serviceID)
	m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
		rt.Process = domain.ProcessFailed
		rt.Tunnel = domain.TunnelFailed
		rt.Error = m.log.Redact(err.Error())
	})
	m.mu.Unlock()
}

func (m *Manager) refreshHealth(ctx context.Context, serviceID string) {
	profile, err := m.profiles.Get(serviceID)
	if err != nil {
		return
	}
	m.mu.Lock()
	child := m.owned[serviceID]
	var logs *logBuffer
	if child != nil {
		logs = child.logs
	}
	m.mu.Unlock()

	m.mu.Lock()
	confirmed := ""
	if rt := m.runtimes[serviceID]; rt != nil {
		confirmed = rt.ConfirmedPublicURL
	}
	procRunning := false
	if profile.Provider == domain.PublishProviderNgrok {
		procRunning = m.ngrokRunning(serviceID)
	} else if child != nil && child.cmd != nil {
		procRunning = !child.stopping.Load()
	}
	m.mu.Unlock()

	var tunnel domain.TunnelConnectivity
	var tunnelDetail string
	if profile.Provider == domain.PublishProviderNgrok {
		if procRunning {
			tunnel = domain.TunnelConnected
			tunnelDetail = "ngrok session active"
		} else {
			tunnel = domain.TunnelUnknown
		}
	} else {
		tunnel, tunnelDetail = observeTunnel(ctx, profile.MetricsListen, logs)
	}
	origin, originDetail := observeOrigin(ctx, profile)
	public, publicDetail := observePublic(ctx, profile, confirmed)

	m.mu.Lock()
	m.updateRuntimeLocked(serviceID, func(rt *runtimeState) {
		if rt.Process == domain.ProcessRunning {
			rt.Tunnel = tunnel
			if tunnelDetail != "" {
				rt.Detail = tunnelDetail
			}
		}
		rt.Origin = origin
		if originDetail != "" && (origin == domain.OriginUnavailable || origin == domain.OriginAvailable) {
			rt.Detail = originDetail
		}
		rt.Public = public
		if publicDetail != "" && public != domain.PublicUnverified {
			rt.Detail = publicDetail
		}
	})
	m.mu.Unlock()
}

func (m *Manager) healthLoop(serviceID string) {
	ctx := m.appCtx
	if ctx == nil {
		ctx = context.Background()
	}
	ticker := time.NewTicker(healthInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			cf, cfOK := m.owned[serviceID]
			ng := m.ngrokOwned[serviceID]
			active := (cfOK && cf != nil && !cf.stopping.Load()) || (ng != nil && !ng.stopping.Load())
			m.mu.Unlock()
			if !active {
				return
			}

			m.refreshHealth(ctx, serviceID)
		}
	}
}

func (m *Manager) runtime(serviceID string) *runtimeState {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rt, ok := m.runtimes[serviceID]; ok {
		return rt
	}
	rt := freshRuntime(serviceID, m.log)
	m.runtimes[serviceID] = rt
	return rt
}

func (m *Manager) setRuntime(serviceID string, rt *runtimeState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runtimes[serviceID] = rt
}

// ListProfiles returns persisted publication profiles.
func (m *Manager) ListProfiles() []domain.PublishedServiceProfile { return m.profiles.List() }

// Profile returns one persisted profile.
func (m *Manager) Profile(id string) (domain.PublishedServiceProfile, error) {
	return m.profiles.Get(id)
}

// CreateProfile stores a new profile.
func (m *Manager) CreateProfile(in domain.PublishedServiceInput) (domain.PublishedServiceProfile, error) {
	return m.profiles.Create(in)
}

// UpdateProfile updates a profile.
func (m *Manager) UpdateProfile(id string, in domain.PublishedServiceInput) (domain.PublishedServiceProfile, error) {
	return m.profiles.Update(id, in)
}

// DeleteProfile removes a profile.
func (m *Manager) DeleteProfile(id string) error { return m.profiles.Delete(id) }

// HasTunnelToken reports whether a connector token is stored.
func (m *Manager) HasTunnelToken(serviceID string) bool {
	p, err := m.profiles.Get(serviceID)
	if err != nil {
		return false
	}
	return m.secrets.HasTunnelToken(p.SecretRef)
}

// DeleteTunnelToken removes the stored connector token.
func (m *Manager) DeleteTunnelToken(secretRef string) error {
	return m.secrets.DeleteTunnelToken(secretRef)
}

// IsRunning reports whether this process owns a live connector child.
func (m *Manager) IsRunning(serviceID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ngrokRunning(serviceID) {
		return true
	}
	child, ok := m.owned[serviceID]
	return ok && child != nil && child.cmd != nil && !child.stopping.Load()
}

// HasNgrokAuthtoken reports whether the shared ngrok account token is stored.
func (m *Manager) HasNgrokAuthtoken() bool { return m.ngrokSecrets.HasAuthtoken() }

// SetNgrokAuthtoken stores the shared ngrok account token.
func (m *Manager) SetNgrokAuthtoken(token string) error {
	if m.anyNgrokActive() {
		return errors.New("stop all ngrok publications before changing the authtoken")
	}
	return m.ngrokSecrets.SetAuthtoken(token)
}

// DeleteNgrokAuthtoken removes the shared ngrok account token.
func (m *Manager) DeleteNgrokAuthtoken() error {
	if m.anyNgrokActive() {
		return errors.New("stop all ngrok publications before removing the authtoken")
	}
	return m.ngrokSecrets.DeleteAuthtoken()
}

// RefreshHealth updates health observations immediately.
func (m *Manager) RefreshHealth(ctx context.Context, serviceID string) {
	m.refreshHealth(ctx, serviceID)
}

// VerifyPublicEndpoint runs an explicit public HTTPS probe.
func (m *Manager) VerifyPublicEndpoint(ctx context.Context, profile domain.PublishedServiceProfile) (domain.PublicVerification, string) {
	confirmed := ""
	if status, err := m.Status(profile.ID); err == nil {
		confirmed = status.Runtime.ConfirmedPublicURL
	}
	return observePublic(ctx, profile, confirmed)
}

// RecordPublicationConsent stamps acknowledgement; tunnelRoutesAck is Cloudflare-only.
func (m *Manager) RecordConsent(id string, tunnelRoutesAck, exposureScopeAck bool) error {
	return m.profiles.RecordPublicationConsent(id, tunnelRoutesAck, exposureScopeAck)
}

func (m *Manager) updateRuntimeLocked(serviceID string, fn func(*runtimeState)) {
	rt, ok := m.runtimes[serviceID]
	if !ok {
		rt = freshRuntime(serviceID, m.log)
		m.runtimes[serviceID] = rt
	}
	fn(rt)
}
