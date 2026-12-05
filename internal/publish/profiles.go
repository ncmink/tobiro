// Package publish implements local service publication (tunnel connectors).
package publish

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"tobiro/internal/domain"
	"tobiro/internal/security"
	"tobiro/internal/store"
)

// ProfileService manages persisted publication profiles.
type ProfileService struct {
	store *store.Store
}

// NewProfileService creates the profile service.
func NewProfileService(s *store.Store) *ProfileService {
	return &ProfileService{store: s}
}

// List returns every publication profile.
func (s *ProfileService) List() []domain.PublishedServiceProfile {
	var out []domain.PublishedServiceProfile
	s.store.Read(func(d *store.Data) {
		out = make([]domain.PublishedServiceProfile, len(d.PublishedServices))
		copy(out, d.PublishedServices)
	})
	return out
}

// Get returns one profile by id.
func (s *ProfileService) Get(id string) (domain.PublishedServiceProfile, error) {
	var (
		found domain.PublishedServiceProfile
		ok    bool
	)
	s.store.Read(func(d *store.Data) {
		for _, p := range d.PublishedServices {
			if p.ID == id {
				found, ok = p, true
				return
			}
		}
	})
	if !ok {
		return domain.PublishedServiceProfile{}, fmt.Errorf("published service %s: %w", id, domain.ErrNotFound)
	}
	return found, nil
}

// GetByTunnelID finds a profile for a Cloudflare tunnel uuid (at most one in MVP).
func (s *ProfileService) GetByTunnelID(tunnelID string) (domain.PublishedServiceProfile, error) {
	tunnelID = strings.TrimSpace(tunnelID)
	var (
		found domain.PublishedServiceProfile
		count int
	)
	s.store.Read(func(d *store.Data) {
		for _, p := range d.PublishedServices {
			if p.TunnelID == tunnelID {
				found = p
				count++
			}
		}
	})
	if count == 0 {
		return domain.PublishedServiceProfile{}, fmt.Errorf("tunnel %s: %w", tunnelID, domain.ErrNotFound)
	}
	if count > 1 {
		return domain.PublishedServiceProfile{}, fmt.Errorf("tunnel %s is referenced by more than one profile", tunnelID)
	}
	return found, nil
}

// Create stores a new profile. AutoReconnect defaults false; StartAtLaunch must
// be set explicitly — new profiles never auto-start.
func (s *ProfileService) Create(in domain.PublishedServiceInput) (domain.PublishedServiceProfile, error) {
	if err := in.Validate(); err != nil {
		return domain.PublishedServiceProfile{}, err
	}
	in = in.Normalise()
	now := time.Now()
	id := uuid.NewString()
	profile := domain.PublishedServiceProfile{
		ID:               id,
		Name:             in.Name,
		Provider:         in.Provider,
		TunnelID:         in.TunnelID,
		TunnelName:       in.TunnelName,
		AuthMode:         in.AuthMode,
		SecretRef:        security.BuildSecretRef(id, "tunnel"),
		OriginHost:       in.OriginHost,
		OriginPort:       in.OriginPort,
		OriginPath:       in.OriginPath,
		PublicHostname:   in.PublicHostname,
		PublicPath:       in.PublicPath,
		CloudflaredPath:  in.CloudflaredPath,
		TunnelConfigPath: in.TunnelConfigPath,
		MetricsListen:    pickMetricsListen(in.MetricsListen, id),
		NgrokDomainMode:  in.NgrokDomainMode,
		NgrokEndpointURL: in.NgrokEndpointURL,
		ExposureScope:    in.ExposureScope,
		AutoReconnect:    in.AutoReconnect,
		StartAtLaunch:    in.StartAtLaunch,
		Notes:            in.Notes,
		ConfigRevision:   1,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if profile.Provider == domain.PublishProviderNgrok {
		profile.SecretRef = ""
		profile.TunnelID = ""
		profile.MetricsListen = ""
	}
	err := s.store.Update(func(d *store.Data) error {
		if err := ensureUniqueName(d, profile.Name, ""); err != nil {
			return err
		}
		if profile.Provider != domain.PublishProviderNgrok {
			if err := ensureUniqueTunnel(d, profile.TunnelID, ""); err != nil {
				return err
			}
		}
		d.PublishedServices = append(d.PublishedServices, profile)
		return nil
	})
	if err != nil {
		return domain.PublishedServiceProfile{}, err
	}
	return profile, nil
}

// Update replaces editable fields on an existing profile.
func (s *ProfileService) Update(id string, in domain.PublishedServiceInput) (domain.PublishedServiceProfile, error) {
	if err := in.Validate(); err != nil {
		return domain.PublishedServiceProfile{}, err
	}
	in = in.Normalise()
	var updated domain.PublishedServiceProfile
	err := s.store.Update(func(d *store.Data) error {
		idx := -1
		for i, p := range d.PublishedServices {
			if p.ID == id {
				idx = i
				updated = p
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf("published service %s: %w", id, domain.ErrNotFound)
		}
		if err := ensureUniqueName(d, in.Name, id); err != nil {
			return err
		}
		if in.Provider != domain.PublishProviderNgrok {
			if err := ensureUniqueTunnel(d, in.TunnelID, id); err != nil {
				return err
			}
		}
		if sensitivePublicationChange(updated, in) {
			updated.ConfigRevision++
			updated.PublicationAcknowledgedAt = nil
			updated.TunnelRoutesAcknowledgedAt = nil
			updated.ExposureScopeAcknowledgedAt = nil
			updated.ConsentConfigRevision = 0
		}
		updated.Provider = in.Provider
		updated.Name = in.Name
		updated.TunnelID = in.TunnelID
		updated.TunnelName = in.TunnelName
		updated.AuthMode = in.AuthMode
		updated.OriginHost = in.OriginHost
		updated.OriginPort = in.OriginPort
		updated.OriginPath = in.OriginPath
		updated.PublicHostname = in.PublicHostname
		updated.PublicPath = in.PublicPath
		updated.NgrokDomainMode = in.NgrokDomainMode
		updated.NgrokEndpointURL = in.NgrokEndpointURL
		updated.ExposureScope = in.ExposureScope
		updated.CloudflaredPath = in.CloudflaredPath
		updated.TunnelConfigPath = in.TunnelConfigPath
		if in.MetricsListen != "" {
			updated.MetricsListen = in.MetricsListen
		}
		updated.AutoReconnect = in.AutoReconnect
		updated.StartAtLaunch = in.StartAtLaunch
		updated.Notes = in.Notes
		updated.UpdatedAt = time.Now()
		d.PublishedServices[idx] = updated
		return nil
	})
	if err != nil {
		return domain.PublishedServiceProfile{}, err
	}
	return updated, nil
}

// Delete removes a profile from the store. The caller must stop any runtime and
// delete secrets separately.
func (s *ProfileService) Delete(id string) error {
	return s.store.Update(func(d *store.Data) error {
		for i, p := range d.PublishedServices {
			if p.ID == id {
				d.PublishedServices = append(d.PublishedServices[:i], d.PublishedServices[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("published service %s: %w", id, domain.ErrNotFound)
	})
}

// RecordPublicationConsent stamps acknowledgement on a profile.
func (s *ProfileService) RecordPublicationConsent(id string, tunnelRoutesAck, exposureScopeAck bool) error {
	now := time.Now().UTC()
	return s.store.Update(func(d *store.Data) error {
		for i, p := range d.PublishedServices {
			if p.ID != id {
				continue
			}
			d.PublishedServices[i].PublicationAcknowledgedAt = &now
			if tunnelRoutesAck {
				d.PublishedServices[i].TunnelRoutesAcknowledgedAt = &now
			}
			if exposureScopeAck {
				d.PublishedServices[i].ExposureScopeAcknowledgedAt = &now
			}
			d.PublishedServices[i].ConsentConfigRevision = d.PublishedServices[i].ConfigRevision
			d.PublishedServices[i].UpdatedAt = now
			return nil
		}
		return fmt.Errorf("published service %s: %w", id, domain.ErrNotFound)
	})
}

// ensureUniqueName and ensureUniqueTunnel run inside store.Update, which already
// holds the store lock; they must not call store.Read (RWMutex is not reentrant).
func ensureUniqueName(d *store.Data, name, exceptID string) error {
	want := foldName(name)
	for _, p := range d.PublishedServices {
		if p.ID != exceptID && foldName(p.Name) == want {
			return fmt.Errorf("a published service called %q already exists", name)
		}
	}
	return nil
}

func ensureUniqueTunnel(d *store.Data, tunnelID, exceptID string) error {
	for _, p := range d.PublishedServices {
		if p.ID != exceptID && p.TunnelID == tunnelID {
			return errors.New("another publication already uses this Cloudflare tunnel id")
		}
	}
	return nil
}

func pickMetricsListen(override, serviceID string) string {
	if override != "" {
		return override
	}
	return domain.DefaultMetricsListen(serviceID)
}

func foldName(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func sensitivePublicationChange(p domain.PublishedServiceProfile, in domain.PublishedServiceInput) bool {
	return p.Provider != in.Provider ||
		p.TunnelID != in.TunnelID ||
		p.OriginHost != in.OriginHost ||
		p.OriginPort != in.OriginPort ||
		p.OriginPath != in.OriginPath ||
		p.PublicHostname != in.PublicHostname ||
		p.PublicPath != in.PublicPath ||
		p.TunnelConfigPath != in.TunnelConfigPath ||
		p.NgrokDomainMode != in.NgrokDomainMode ||
		p.NgrokEndpointURL != in.NgrokEndpointURL ||
		p.ExposureScope != in.ExposureScope
}
