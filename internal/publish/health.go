package publish

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"tobiro/internal/domain"
	"tobiro/internal/publish/cloudflare"
)

// observeOrigin probes the configured loopback origin.
func observeOrigin(ctx context.Context, profile domain.PublishedServiceProfile) (domain.OriginAvailability, string) {
	url := profile.OriginURL()
	res, err := getProbe(ctx, loopbackProbeClient, url, probeBodyLimit)
	if err != nil {
		return domain.OriginUnavailable, "origin did not answer"
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, probeBodyLimit))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 500:
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			return domain.OriginAvailable, fmt.Sprintf("origin answered HTTP %d (authorization not verified)", res.StatusCode)
		}
		return domain.OriginAvailable, fmt.Sprintf("origin HTTP %d", res.StatusCode)
	default:
		return domain.OriginUnavailable, fmt.Sprintf("origin HTTP %d", res.StatusCode)
	}
}

// VerifyPublicEndpoint runs an explicit public HTTPS probe (no credentials).
func VerifyPublicEndpoint(ctx context.Context, profile domain.PublishedServiceProfile, confirmed string) (domain.PublicVerification, string) {
	return observePublic(ctx, profile, confirmed)
}

// observePublic optionally probes the public HTTPS endpoint.
func observePublic(ctx context.Context, profile domain.PublishedServiceProfile, confirmed string) (domain.PublicVerification, string) {
	raw := domain.EffectivePublicURL(profile, confirmed)
	if raw == "" {
		return domain.PublicUnverified, "no public URL configured"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return domain.PublicUnknown, err.Error()
	}
	req.Header.Del("Authorization")
	res, err := publicProbeClient.Do(req)
	if err != nil {
		return domain.PublicUnreachable, "public endpoint did not answer"
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, publicProbeLimit))
	if profile.Provider == domain.PublishProviderNgrok {
		return classifyNgrokPublicStatus(res.StatusCode, res.Header.Get("Ngrok-Error-Code"))
	}
	return classifyPublicStatus(res.StatusCode)
}

// classifyNgrokPublicStatus separates ngrok edge errors (which carry an
// Ngrok-Error-Code header) from responses produced by the local app. Any app
// response — including 404 for a path it does not serve — proves the tunnel works.
func classifyNgrokPublicStatus(code int, edgeErr string) (domain.PublicVerification, string) {
	detail := fmt.Sprintf("public HTTP %d", code)
	if edgeErr != "" {
		return domain.PublicUnreachable, fmt.Sprintf("%s — ngrok edge error %s (endpoint offline or not reachable)", detail, edgeErr)
	}
	switch {
	case code == http.StatusNotFound:
		return domain.PublicReachable, detail + " from the app — tunnel works; this path has no route in the app"
	case code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout:
		return domain.PublicUnreachable, detail + " — ngrok could not reach the local service"
	case code >= 500:
		return domain.PublicHTTPError, detail + " — the local service returned a server error"
	case code == http.StatusUnauthorized:
		return domain.PublicReachable, detail + " (authorization not verified)"
	case code > 0:
		return domain.PublicReachable, detail
	}
	return domain.PublicUnreachable, detail
}

// classifyPublicStatus maps an HTTP status from the public URL to a verdict.
// 401/403/405/406 still prove the request reached the app (MCP endpoints
// commonly reject a bare GET), so they count as reachable.
func classifyPublicStatus(code int) (domain.PublicVerification, string) {
	detail := fmt.Sprintf("public HTTP %d", code)
	switch {
	case code == http.StatusNotFound:
		return domain.PublicHTTPError, detail + " — no route for this path (check the ingress path or the app's route)"
	case code == 530 || code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout:
		return domain.PublicUnreachable, detail + " — Cloudflare could not reach the local service through the tunnel"
	case code >= 500:
		return domain.PublicHTTPError, detail + " — the local service returned a server error"
	case code == http.StatusUnauthorized:
		return domain.PublicReachable, detail + " (MCP authorization not verified)"
	case code > 0:
		return domain.PublicReachable, detail
	}
	return domain.PublicUnreachable, detail
}

// observeTunnel combines metrics readiness and recent log observations.
func observeTunnel(ctx context.Context, metricsListen string, logs *logBuffer) (domain.TunnelConnectivity, string) {
	if metricsListen != "" {
		if err := assertMetricsLoopback(metricsListen); err != nil {
			return domain.TunnelUnknown, err.Error()
		}
		ready, detail, err := cloudflare.MetricsReady(ctx, metricsListen)
		if err == nil && ready {
			return domain.TunnelConnected, detail
		}
		if err == nil && !ready {
			return domain.TunnelConnecting, detail
		}
		if err != nil {
			if dialErr := cloudflare.DialMetricsTCP(ctx, metricsListen); dialErr == nil {
				return domain.TunnelConnecting, "metrics port open, awaiting readiness"
			}
		}
	}
	for _, line := range logs.snapshot() {
		if connected, detail := cloudflare.ObserveLogLine(line); connected {
			if strings.Contains(detail, "registered") {
				return domain.TunnelConnecting, "log: " + detail
			}
		}
	}
	return domain.TunnelUnknown, ""
}
