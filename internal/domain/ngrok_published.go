package domain

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// PublishProviderNgrok uses the embedded ngrok Go agent (BYOA).
const PublishProviderNgrok PublishProvider = "ngrok"

// NgrokDomainMode selects assigned vs explicit public base URL.
type NgrokDomainMode string

const (
	NgrokDomainAssigned NgrokDomainMode = "assigned"
	NgrokDomainExplicit NgrokDomainMode = "explicit"
)

// ExposureScope limits what paths ngrok may forward to the origin.
type ExposureScope string

const (
	ExposurePathOnly    ExposureScope = "path_only"
	ExposureWholeOrigin ExposureScope = "whole_origin"
)

// NgrokAuthtokenRef is the fixed OS credential store key for the account token.
const NgrokAuthtokenRef = "tobiro/ngrok/authtoken"

func normaliseNgrok(in *PublishedServiceInput) {
	if in.NgrokDomainMode == "" {
		in.NgrokDomainMode = NgrokDomainAssigned
	}
	if in.ExposureScope == "" {
		in.ExposureScope = ExposurePathOnly
	}
	in.NgrokEndpointURL = strings.TrimSpace(in.NgrokEndpointURL)
	syncNgrokPaths(in)
}

// syncNgrokPaths copies the published path into origin path when the UI collects them separately.
func syncNgrokPaths(in *PublishedServiceInput) {
	if in.Provider != PublishProviderNgrok {
		return
	}
	if in.ExposureScope == ExposureWholeOrigin {
		return
	}
	if strings.TrimSpace(in.OriginPath) != "" {
		return
	}
	pub := strings.TrimSpace(in.PublicPath)
	if pub == "" || pub == "/" {
		return
	}
	if !strings.HasPrefix(pub, "/") {
		pub = "/" + pub
	}
	in.OriginPath = pub
}

func validateNgrokInput(in PublishedServiceInput) error {
	normaliseNgrok(&in)
	if in.NgrokDomainMode != NgrokDomainAssigned && in.NgrokDomainMode != NgrokDomainExplicit {
		return fmt.Errorf("invalid ngrok domain mode %q", in.NgrokDomainMode)
	}
	if in.ExposureScope != ExposurePathOnly && in.ExposureScope != ExposureWholeOrigin {
		return fmt.Errorf("invalid exposure scope %q", in.ExposureScope)
	}
	if err := validateLoopbackOrigin(in.OriginHost, in.OriginPort, in.OriginPath); err != nil {
		return err
	}
	switch in.NgrokDomainMode {
	case NgrokDomainAssigned:
		if in.PublicHostname != "" {
			if err := validatePublicHostnameOnly(in.PublicHostname); err != nil {
				return err
			}
		}
	case NgrokDomainExplicit:
		if err := validateNgrokEndpointBase(in.NgrokEndpointURL); err != nil {
			return err
		}
	}
	if in.PublicPath != "" {
		path := in.PublicPath
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		if !originPathPattern.MatchString(path) {
			return fmt.Errorf("public path %q contains invalid characters", in.PublicPath)
		}
	}
	if len(in.Notes) > 2000 {
		return errors.New("notes are too long (max 2000 characters)")
	}
	return nil
}

func validatePublicHostnameOnly(host string) error {
	if strings.Contains(host, "@") || strings.Contains(host, "/") {
		return errors.New("public hostname must not contain credentials or paths")
	}
	if !publicHostPattern.MatchString(host) {
		return fmt.Errorf("public hostname %q is invalid", host)
	}
	return nil
}

func validateNgrokEndpointBase(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("ngrok endpoint URL is required in explicit domain mode")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("ngrok endpoint URL: %w", err)
	}
	if u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("ngrok endpoint URL must be https with no query, fragment, or userinfo")
	}
	if u.Path != "" && u.Path != "/" {
		return errors.New("ngrok endpoint URL must not include a path — set the public path separately")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return errors.New("ngrok endpoint URL must include a host")
	}
	return validatePublicHostnameOnly(host)
}

// EffectivePublicURL prefers a runtime-confirmed URL (ngrok assigned domain) over stored metadata.
func EffectivePublicURL(p PublishedServiceProfile, confirmed string) string {
	if c := strings.TrimSpace(confirmed); c != "" {
		return c
	}
	return p.PublicURL()
}