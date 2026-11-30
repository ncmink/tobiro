package publish

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	probeTimeout     = 3 * time.Second
	probeBodyLimit   = 4096
	publicProbeLimit = 8192
)

// loopbackProbeClient performs bounded GET probes without redirects or auth headers.
var loopbackProbeClient = &http.Client{
	Timeout: probeTimeout,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return errors.New("redirects are not allowed for health probes")
	},
}

// publicProbeClient probes public HTTPS endpoints explicitly (no credentials).
var publicProbeClient = &http.Client{
	Timeout: probeTimeout,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 1 {
			return errors.New("redirects are not allowed for public verification")
		}
		return nil
	},
}

func assertLoopbackProbeTarget(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported probe scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("probe URL has no host")
	}
	ip := net.ParseIP(host)
	if ip != nil {
		if !ip.IsLoopback() {
			return fmt.Errorf("probe host %q is not loopback", host)
		}
		return nil
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	return fmt.Errorf("probe host %q is not loopback", host)
}

func assertMetricsLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip != nil {
		if !ip.IsLoopback() {
			return fmt.Errorf("metrics address %q is not loopback", addr)
		}
		return nil
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	return fmt.Errorf("metrics address %q is not loopback", addr)
}

func getProbe(ctx context.Context, client *http.Client, rawURL string, limit int64) (*http.Response, error) {
	if err := assertLoopbackProbeTarget(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Del("Authorization")
	return client.Do(req)
}