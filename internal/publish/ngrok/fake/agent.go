package fake

import (
	"context"
	"crypto/tls"
	"net/url"
	"sync"
	"time"

	n "golang.ngrok.com/ngrok/v2"
)

// Agent is a deterministic ngrok agent for unit tests.
type Agent struct {
	PublicHost string
	ConnectErr error
	ForwardErr error

	mu         sync.Mutex
	sessionCtx context.Context
}

// Connect mirrors the real SDK: the session (and its endpoints) ends when ctx ends.
func (a *Agent) Connect(ctx context.Context) error {
	if a.ConnectErr != nil {
		return a.ConnectErr
	}
	a.mu.Lock()
	a.sessionCtx = ctx
	a.mu.Unlock()
	return nil
}

func (a *Agent) Disconnect() error { return nil }

func (a *Agent) Session() (n.AgentSession, error) { return nil, nil }

func (a *Agent) Endpoints() []n.Endpoint { return nil }

func (a *Agent) Listen(context.Context, ...n.EndpointOption) (n.EndpointListener, error) {
	return nil, nil
}

func (a *Agent) Forward(ctx context.Context, _ *n.Upstream, _ ...n.EndpointOption) (n.EndpointForwarder, error) {
	if a.ForwardErr != nil {
		return nil, a.ForwardErr
	}
	host := a.PublicHost
	if host == "" {
		host = "fake.ngrok-free.app"
	}
	a.mu.Lock()
	sessionCtx := a.sessionCtx
	a.mu.Unlock()
	if sessionCtx == nil {
		sessionCtx = context.Background()
	}
	ep := &endpoint{url: &url.URL{Scheme: "https", Host: host}}
	go func() {
		select {
		case <-ctx.Done():
		case <-sessionCtx.Done():
		case <-ep.doneChan():
			return
		}
		_ = ep.CloseWithContext(context.Background())
	}()
	return ep, nil
}

type endpoint struct {
	url  *url.URL
	mu   sync.Mutex
	done chan struct{}
	once sync.Once
}

func (e *endpoint) Agent() n.Agent       { return nil }
func (e *endpoint) PoolingEnabled() bool { return false }
func (e *endpoint) Bindings() []string   { return nil }
func (e *endpoint) Close() error         { return e.CloseWithContext(context.Background()) }
func (e *endpoint) CloseWithContext(context.Context) error {
	e.once.Do(func() { close(e.done) })
	return nil
}
func (e *endpoint) Description() string              { return "" }
func (e *endpoint) Done() <-chan struct{}            { return e.doneChan() }
func (e *endpoint) Wait()                            { <-e.Done() }
func (e *endpoint) ID() string                       { return "fake-endpoint" }
func (e *endpoint) Metadata() string                 { return "" }
func (e *endpoint) Name() string                     { return "" }
func (e *endpoint) Protocol() string                 { return "https" }
func (e *endpoint) AgentTLSTermination() *tls.Config { return nil }
func (e *endpoint) TrafficPolicy() string            { return "" }
func (e *endpoint) URL() *url.URL {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.url
}
func (e *endpoint) CreatedAt() time.Time     { return time.Now() }
func (e *endpoint) UpdatedAt() time.Time     { return time.Now() }
func (e *endpoint) TunnelSessionID() string  { return "fake-session" }
func (e *endpoint) TunnelID() string         { return "fake-tunnel" }
func (e *endpoint) UpstreamProtocol() string { return "http" }
func (e *endpoint) UpstreamURL() url.URL {
	return url.URL{Scheme: "http", Host: "127.0.0.1:1"}
}
func (e *endpoint) UpstreamTLSClientConfig() *tls.Config { return nil }
func (e *endpoint) ProxyProtocol() n.ProxyProtoVersion   { return "" }

func (e *endpoint) doneChan() <-chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done == nil {
		e.done = make(chan struct{})
	}
	return e.done
}

// NewAgentFactory returns an AgentFactory that serves fake agents.
func NewAgentFactory(a *Agent) func(...n.AgentOption) (n.Agent, error) {
	return func(...n.AgentOption) (n.Agent, error) {
		if a == nil {
			a = &Agent{}
		}
		return a, nil
	}
}
