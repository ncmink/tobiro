package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"tobiro/internal/domain"
	"tobiro/internal/publish/cloudflare"
	"tobiro/internal/security"
)

func (a *App) buildPublishedView(p domain.PublishedServiceProfile) PublishedServiceView {
	hasToken := false
	hasNgrok := false
	confirmed := ""
	if a.publisher != nil {
		hasToken = a.publisher.HasTunnelToken(p.ID)
		hasNgrok = a.publisher.HasNgrokAuthtoken()
		if st, err := a.publisher.Status(p.ID); err == nil {
			confirmed = st.Runtime.ConfirmedPublicURL
		}
	}
	return PublishedServiceView{
		PublishedServiceProfile: p,
		HasTunnelToken:          hasToken,
		HasNgrokAuthtoken:       hasNgrok,
		OriginURL:               p.OriginURL(),
		PublicURL:               p.PublicURL(),
		EffectivePublicURL:      domain.EffectivePublicURL(p, confirmed),
		ConsentCurrent:          publicationConsentCurrent(p),
		EffectiveConfigPath:     cloudflare.TunnelConfigPath(p),
	}
}

func publicationConsentCurrent(p domain.PublishedServiceProfile) bool {
	if p.ConsentConfigRevision != p.ConfigRevision || p.PublicationAcknowledgedAt == nil {
		return false
	}
	if p.Provider == domain.PublishProviderNgrok {
		return p.ExposureScopeAcknowledgedAt != nil
	}
	return p.TunnelRoutesAcknowledgedAt != nil
}

// ValidatePublishedIngress runs `cloudflared tunnel --config <file> ingress validate`
// (plus `ingress rule <publicUrl>` when valid) so users need not copy commands.
func (a *App) ValidatePublishedIngress(input IngressValidateInput) (IngressValidationView, error) {
	if p := strings.TrimSpace(input.TunnelConfigPath); p != "" {
		if err := domain.ValidateTunnelConfigPath(p); err != nil {
			return IngressValidationView{}, err
		}
	}
	path := cloudflare.TunnelConfigPath(domain.PublishedServiceProfile{
		Name:             input.Name,
		TunnelID:         input.TunnelID,
		TunnelConfigPath: input.TunnelConfigPath,
	})
	if path == "" {
		return IngressValidationView{}, fmt.Errorf(
			"no config file found — set a config path, or create ~/.cloudflared/tobiro-<name>.yaml with the setup script")
	}
	info, err := cloudflare.Detect(a.ctx, strings.TrimSpace(input.CloudflaredPath))
	if err != nil {
		return IngressValidationView{}, fmt.Errorf("cloudflared is required to validate ingress: %w", err)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	res, err := cloudflare.ValidateIngress(ctx, info.Path, path, input.PublicURL)
	if err != nil {
		return IngressValidationView{ConfigPath: res.ConfigPath}, err
	}
	return IngressValidationView(res), nil
}

// PickTunnelConfigFile lets the user choose a cloudflared ingress YAML.
func (a *App) PickTunnelConfigFile() (string, error) {
	dialog := application.Get().Dialog.OpenFile()
	dialog.SetMessage("Choose a cloudflared config file")
	dialog.AddFilter("cloudflared config", "*.yaml;*.yml")
	if home, err := os.UserHomeDir(); err == nil {
		dialog.SetDirectory(filepath.Join(home, ".cloudflared"))
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("could not open the file dialog: %w", err)
	}
	return strings.TrimSpace(path), nil
}

func (a *App) fetchTunnelTokenIfNeeded(in domain.PublishedServiceInput, pasted string) (string, error) {
	if token := strings.TrimSpace(pasted); token != "" {
		return token, nil
	}
	override := strings.TrimSpace(in.CloudflaredPath)
	info, err := cloudflare.Detect(a.ctx, override)
	if err != nil {
		return "", fmt.Errorf("cloudflared is required to fetch the connector token automatically: %w", err)
	}
	if err := cloudflare.ValidateAuthMode(a.ctx, info.Path, domain.TunnelAuthRemotelyManagedToken); err != nil {
		return "", err
	}
	token, err := cloudflare.FetchConnectorToken(a.ctx, info.Path, in.TunnelID)
	if err != nil {
		return "", err
	}
	a.log.Info("Fetched connector token for tunnel %s via cloudflared", in.TunnelID)
	return token, nil
}

func (a *App) notifyPublicationChanged(serviceID string) {
	if a.publisher == nil {
		return
	}
	view, err := a.GetPublishedService(serviceID)
	if err != nil {
		a.bridge.Notify(domain.EventPublicationChanged, serviceID)
		return
	}
	a.bridge.Notify(domain.EventPublicationChanged, view)
}

// ListPublishedServices returns every publication profile with summary metadata.
func (a *App) ListPublishedServices() ([]PublishedServiceView, error) {
	if a.publisher == nil {
		return nil, nil
	}
	out := make([]PublishedServiceView, 0)
	for _, p := range a.publisher.ListProfiles() {
		out = append(out, a.buildPublishedView(p))
	}
	return out, nil
}

// GetPublishedService returns one publication profile.
func (a *App) GetPublishedService(serviceID string) (PublishedServiceDetailView, error) {
	if a.publisher == nil {
		return PublishedServiceDetailView{}, fmt.Errorf("published services are unavailable")
	}
	status, err := a.publisher.Status(serviceID)
	if err != nil {
		return PublishedServiceDetailView{}, a.describe(err)
	}
	return PublishedServiceDetailView{
		Service: a.buildPublishedView(status.Profile),
		Runtime: PublishedServiceRuntimeView{
			PublicationRuntime: status.Runtime,
			LogTail:            status.LogTail,
		},
	}, nil
}

// CreatePublishedService stores a new publication profile.
func (a *App) CreatePublishedService(input PublishedServiceInputView) (PublishedServiceView, error) {
	if a.publisher == nil {
		return PublishedServiceView{}, fmt.Errorf("published services are unavailable")
	}
	in := input.PublishedServiceInput.Normalise()
	if err := in.Validate(); err != nil {
		return PublishedServiceView{}, err
	}
	p, err := a.publisher.CreateProfile(in)
	if err != nil {
		return PublishedServiceView{}, a.describe(err)
	}
	if in.Provider == domain.PublishProviderNgrok {
		a.log.Info("Added ngrok published service %q", p.Name)
	} else {
		token, err := a.fetchTunnelTokenIfNeeded(in, input.TunnelToken)
		if err != nil {
			_ = a.publisher.DeleteProfile(p.ID)
			return PublishedServiceView{}, a.describe(err)
		}
		if err := a.publisher.SetTunnelToken(p.ID, token); err != nil {
			_ = a.publisher.DeleteProfile(p.ID)
			return PublishedServiceView{}, a.describe(err)
		}
		a.log.Info("Added published service %q tunnel=%s", p.Name, p.TunnelID)
	}
	view := a.buildPublishedView(p)
	a.notifyPublicationChanged(p.ID)
	return view, nil
}

// UpdatePublishedService edits a publication profile.
func (a *App) UpdatePublishedService(serviceID string, input PublishedServiceInputView) (PublishedServiceView, error) {
	if a.publisher == nil {
		return PublishedServiceView{}, fmt.Errorf("published services are unavailable")
	}
	if a.publisher.IsRunning(serviceID) {
		if err := a.publisher.Stop(a.ctx, serviceID); err != nil {
			return PublishedServiceView{}, a.describe(err)
		}
	}
	in := input.PublishedServiceInput.Normalise()
	if err := in.Validate(); err != nil {
		return PublishedServiceView{}, err
	}
	p, err := a.publisher.UpdateProfile(serviceID, in)
	if err != nil {
		return PublishedServiceView{}, a.describe(err)
	}
	if in.Provider != domain.PublishProviderNgrok {
		switch {
		case strings.TrimSpace(input.TunnelToken) != "":
			if err := a.publisher.SetTunnelToken(p.ID, strings.TrimSpace(input.TunnelToken)); err != nil {
				return PublishedServiceView{}, a.describe(err)
			}
		case input.FetchTunnelToken || !a.publisher.HasTunnelToken(p.ID):
			token, err := a.fetchTunnelTokenIfNeeded(in, "")
			if err != nil {
				return PublishedServiceView{}, a.describe(err)
			}
			if err := a.publisher.SetTunnelToken(p.ID, token); err != nil {
				return PublishedServiceView{}, a.describe(err)
			}
		}
	}
	a.log.Info("Updated published service %q", p.Name)
	view := a.buildPublishedView(p)
	a.notifyPublicationChanged(p.ID)
	return view, nil
}

// DeletePublishedService removes a profile after stopping a running connector.
func (a *App) DeletePublishedService(serviceID string) error {
	if a.publisher == nil {
		return fmt.Errorf("published services are unavailable")
	}
	if a.publisher.IsRunning(serviceID) {
		return fmt.Errorf("stop this published service before deleting it")
	}
	profile, err := a.publisher.Profile(serviceID)
	if err != nil {
		return a.describe(err)
	}
	if profile.SecretRef != "" {
		_ = a.publisher.DeleteTunnelToken(profile.SecretRef)
	}
	if err := a.publisher.DeleteProfile(serviceID); err != nil {
		return a.describe(err)
	}
	a.log.Info("Deleted published service %s", serviceID)
	a.bridge.Notify(domain.EventPublicationChanged, serviceID)
	return nil
}

// RecordPublicationConsent stores user acknowledgement for the current revision.
func (a *App) RecordPublicationConsent(input PublicationConsentInput) (PublishedServiceView, error) {
	profile, err := a.publisher.Profile(input.ServiceID)
	if err != nil {
		return PublishedServiceView{}, a.describe(err)
	}
	if !input.AcknowledgePublication {
		return PublishedServiceView{}, errors.New("publication risk acknowledgement is required")
	}
	if profile.Provider == domain.PublishProviderNgrok {
		if !input.AcknowledgeExposureScope {
			return PublishedServiceView{}, errors.New("ngrok exposure scope acknowledgement is required")
		}
	} else if !input.AcknowledgeTunnelRoutes {
		return PublishedServiceView{}, errors.New("tunnel route acknowledgement is required for Cloudflare publications")
	}
	if err := a.publisher.RecordConsent(input.ServiceID, input.AcknowledgeTunnelRoutes, input.AcknowledgeExposureScope); err != nil {
		return PublishedServiceView{}, a.describe(err)
	}
	p, err := a.publisher.Profile(input.ServiceID)
	if err != nil {
		return PublishedServiceView{}, a.describe(err)
	}
	view := a.buildPublishedView(p)
	a.notifyPublicationChanged(p.ID)
	return view, nil
}

// StartPublishedService runs cloudflared for a publication profile.
func (a *App) StartPublishedService(serviceID string) (PublishedServiceDetailView, error) {
	if err := a.publisher.Start(a.ctx, serviceID); err != nil {
		return PublishedServiceDetailView{}, a.describe(err)
	}
	return a.GetPublishedService(serviceID)
}

// StopPublishedService stops the owned connector.
func (a *App) StopPublishedService(serviceID string) (PublishedServiceDetailView, error) {
	if err := a.publisher.Stop(a.ctx, serviceID); err != nil {
		return PublishedServiceDetailView{}, a.describe(err)
	}
	return a.GetPublishedService(serviceID)
}

// RestartPublishedService stops then starts the connector.
func (a *App) RestartPublishedService(serviceID string) (PublishedServiceDetailView, error) {
	if err := a.publisher.Restart(a.ctx, serviceID); err != nil {
		return PublishedServiceDetailView{}, a.describe(err)
	}
	return a.GetPublishedService(serviceID)
}

// GetPublicationStatus returns runtime health for a publication.
func (a *App) GetPublicationStatus(serviceID string) (PublishedServiceRuntimeView, error) {
	status, err := a.publisher.Status(serviceID)
	if err != nil {
		return PublishedServiceRuntimeView{}, a.describe(err)
	}
	return PublishedServiceRuntimeView{
		PublicationRuntime: status.Runtime,
		LogTail:            status.LogTail,
	}, nil
}

// GetPublicationLogs returns bounded connector log lines.
func (a *App) GetPublicationLogs(serviceID string) ([]string, error) {
	status, err := a.publisher.Status(serviceID)
	if err != nil {
		return nil, a.describe(err)
	}
	return status.LogTail, nil
}

// DetectCloudflared reports whether cloudflared is installed and supported.
func (a *App) DetectCloudflared(override string) (CloudflaredDetectView, error) {
	info, err := cloudflare.Detect(a.ctx, override)
	if err != nil {
		msg := err.Error()
		return CloudflaredDetectView{
			Installed: false,
			Message:   msg,
		}, nil
	}
	supported := cloudflare.ValidateAuthMode(a.ctx, info.Path, domain.TunnelAuthRemotelyManagedToken) == nil
	view := CloudflaredDetectView{
		Installed: true,
		Path:      info.Path,
		Version:   info.Version,
		Supported: supported,
	}
	if !supported {
		view.Message = "This cloudflared build is too old for remotely-managed token files (need 2025.4.0 or newer)"
	}
	return view, nil
}

// VerifyPublicEndpoint explicitly probes the configured public HTTPS URL.
func (a *App) VerifyPublicEndpoint(serviceID string) (PublicEndpointVerifyView, error) {
	profile, err := a.publisher.Profile(serviceID)
	if err != nil {
		return PublicEndpointVerifyView{}, a.describe(err)
	}
	state, detail := a.publisher.VerifyPublicEndpoint(context.Background(), profile)
	a.publisher.RefreshHealth(a.ctx, serviceID)
	return PublicEndpointVerifyView{State: state, Detail: detail}, nil
}

const ngrokAuthtokenDashboardURL = "https://dashboard.ngrok.com/get-started/your-authtoken"

// OpenNgrokAuthtokenDashboard opens the ngrok page where users copy their account authtoken.
func (a *App) OpenNgrokAuthtokenDashboard() error {
	return application.Get().Browser.OpenURL(ngrokAuthtokenDashboardURL)
}

// OpenPublishedServiceURL opens the service's public HTTPS URL in the system
// browser (window.open is a no-op inside the Wails webview).
func (a *App) OpenPublishedServiceURL(serviceID string) error {
	profile, err := a.publisher.Profile(serviceID)
	if err != nil {
		return a.describe(err)
	}
	confirmed := ""
	if st, err := a.publisher.Status(serviceID); err == nil {
		confirmed = st.Runtime.ConfirmedPublicURL
	}
	raw := domain.EffectivePublicURL(profile, confirmed)
	if !strings.HasPrefix(raw, "https://") {
		return fmt.Errorf("this service has no public URL")
	}
	return application.Get().Browser.OpenURL(raw)
}

// SetNgrokAuthtoken stores the ngrok account token in the OS credential store.
func (a *App) SetNgrokAuthtoken(token string) error {
	if a.publisher == nil {
		return fmt.Errorf("published services are unavailable")
	}
	if security.IsEphemeralStore(a.secrets) {
		return fmt.Errorf("ngrok requires the OS secure credential store")
	}
	return a.publisher.SetNgrokAuthtoken(strings.TrimSpace(token))
}

// HasNgrokAuthtoken reports whether an ngrok authtoken is saved.
func (a *App) HasNgrokAuthtoken() bool {
	if a.publisher == nil {
		return false
	}
	return a.publisher.HasNgrokAuthtoken()
}

// DeleteNgrokAuthtoken removes the stored ngrok authtoken.
func (a *App) DeleteNgrokAuthtoken() error {
	if a.publisher == nil {
		return fmt.Errorf("published services are unavailable")
	}
	return a.publisher.DeleteNgrokAuthtoken()
}

func (a *App) startPublishedAtLaunch() {
	if a.publisher == nil || a.ctx == nil {
		return
	}
	for _, p := range a.publisher.ListProfiles() {
		if !p.StartAtLaunch {
			continue
		}
		if p.ConsentConfigRevision != p.ConfigRevision {
			continue
		}
		if err := a.publisher.Start(a.ctx, p.ID); err != nil {
			a.log.Warn("Could not start published service %q at launch: %v", p.Name, err)
		}
	}
}
