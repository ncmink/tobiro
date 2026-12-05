package ngrokconnector

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"sync"
)

// LocalProxy forwards inbound HTTP to a loopback origin with optional path isolation.
type LocalProxy struct {
	server   *http.Server
	listener net.Listener
	once     sync.Once
}

// ServeAddr is the loopback URL ngrok should forward to (for example http://127.0.0.1:PORT).
func (p *LocalProxy) ServeAddr() string {
	if p == nil || p.listener == nil {
		return ""
	}
	return "http://" + p.listener.Addr().String()
}

// Close stops the proxy.
func (p *LocalProxy) Close(ctx context.Context) error {
	if p == nil {
		return nil
	}
	var err error
	p.once.Do(func() {
		if p.server != nil {
			err = p.server.Shutdown(ctx)
		}
	})
	return err
}

// StartLocalProxy listens on loopback and proxies to originURL. When wholeOrigin is
// false, only requests under allowedPath are forwarded.
func StartLocalProxy(originURL string, allowedPath string, wholeOrigin bool) (*LocalProxy, error) {
	target, err := url.Parse(originURL)
	if err != nil {
		return nil, fmt.Errorf("origin URL: %w", err)
	}
	if target.Scheme != "http" {
		return nil, fmt.Errorf("origin must be http loopback, got %q", target.Scheme)
	}
	allowed := normalisePublicPath(allowedPath)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.Host = target.Host
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !wholeOrigin {
			if !pathAllowed(r.URL.Path, allowed) {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
		}
		proxy.ServeHTTP(w, r)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	srv := &http.Server{Handler: handler}
	go func() {
		_ = srv.Serve(ln)
	}()
	return &LocalProxy{server: srv, listener: ln}, nil
}

func normalisePublicPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return path.Clean(p)
}

func pathAllowed(requestPath, allowed string) bool {
	clean := path.Clean("/" + strings.TrimPrefix(requestPath, "/"))
	allowed = normalisePublicPath(allowed)
	if allowed == "/" {
		return true
	}
	if clean == allowed {
		return true
	}
	prefix := allowed
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return strings.HasPrefix(clean+"/", prefix) || strings.HasPrefix(clean, prefix)
}

// Drain discards up to limit bytes from r (tests/helpers).
func Drain(r io.Reader, limit int64) {
	_, _ = io.Copy(io.Discard, io.LimitReader(r, limit))
}
