package cloudflare

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const readinessTimeout = 2 * time.Second

// MetricsReady probes the cloudflared metrics listener for the prometheus
// exposition endpoint. A 200 response indicates the connector process is serving
// metrics, which is a structured readiness signal beyond mere process existence.
func MetricsReady(ctx context.Context, metricsListen string) (bool, string, error) {
	if metricsListen == "" {
		return false, "no metrics address configured", nil
	}
	host, _, err := net.SplitHostPort(metricsListen)
	if err != nil {
		return false, "", err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		if !strings.EqualFold(host, "localhost") {
			return false, "", fmt.Errorf("metrics listen address must be loopback")
		}
	}
	addr := metricsListen
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr+"/metrics", nil)
	if err != nil {
		return false, "", err
	}
	client := &http.Client{Timeout: readinessTimeout}
	res, err := client.Do(req)
	if err != nil {
		return false, "", err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("metrics HTTP %d", res.StatusCode), nil
	}
	return true, "metrics listener ready", nil
}

// ObserveLogLine updates tunnel connectivity hints from cloudflared log output.
//
// This supplements metrics probes; it does not replace them.
func ObserveLogLine(line string) (connected bool, detail string) {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "registered tunnel connection"),
		strings.Contains(lower, "connection established"):
		return true, "tunnel connection registered"
	case strings.Contains(lower, "retrying connection"),
		strings.Contains(lower, "connection terminated"):
		return false, strings.TrimSpace(line)
	default:
		return false, ""
	}
}

// DialMetricsTCP checks that the metrics TCP listener accepts connections.
func DialMetricsTCP(ctx context.Context, metricsListen string) error {
	d := net.Dialer{Timeout: readinessTimeout}
	conn, err := d.DialContext(ctx, "tcp", metricsListen)
	if err != nil {
		return err
	}
	return conn.Close()
}