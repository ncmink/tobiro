package ngrokconnector

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	n "golang.ngrok.com/ngrok/v2"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
)

// ConnectTimeout limits how long Connect may block before the attempt is abandoned.
const ConnectTimeout = 45 * time.Second

// AgentFactory creates ngrok agents (overridable in tests).
type AgentFactory func(opts ...n.AgentOption) (n.Agent, error)

// Session owns one ngrok agent + endpoint for a publication.
type Session struct {
	agent    n.Agent
	forward  n.EndpointForwarder
	proxy    *LocalProxy
	public   string
	done     <-chan struct{}
	cancel   context.CancelFunc
	stopOnce sync.Once
	log      *logging.Logger
}

// StartConfig drives a new ngrok publication session.
type StartConfig struct {
	Profile    domain.PublishedServiceProfile
	Authtoken  string
	AppVersion string
	NewAgent   AgentFactory
	Logger     *logging.Logger
}

// Start connects to ngrok and forwards traffic to the configured origin.
func Start(ctx context.Context, cfg StartConfig) (*Session, error) {
	if cfg.Logger == nil {
		cfg.Logger = logging.New()
	}
	factory := cfg.NewAgent
	if factory == nil {
		factory = n.NewAgent
	}
	release := cfg.Logger.Protect(cfg.Authtoken)
	agent, err := factory(
		n.WithAuthtoken(cfg.Authtoken),
		n.WithClientInfo("tobiro", cfg.AppVersion),
	)
	release()
	if err != nil {
		return nil, fmt.Errorf("ngrok agent: %w", err)
	}
	// The SDK closes the agent session when the Connect context ends, so it must live as long as the session.
	sessCtx, cancelSess := context.WithCancel(ctx)
	if err := connectWithTimeout(sessCtx, agent); err != nil {
		cancelSess()
		_ = agent.Disconnect()
		return nil, err
	}

	upstreamAddr, proxy, err := upstreamForProfile(cfg.Profile)
	if err != nil {
		cancelSess()
		_ = agent.Disconnect()
		return nil, err
	}
	opts := endpointOptions(cfg.Profile)
	fwd, err := agent.Forward(sessCtx, n.WithUpstream(upstreamAddr), opts...)
	if err != nil {
		if proxy != nil {
			_ = proxy.Close(context.Background())
		}
		cancelSess()
		_ = agent.Disconnect()
		return nil, mapForwardError(err)
	}
	public, err := confirmedPublicURL(fwd.URL(), cfg.Profile)
	if err != nil {
		_ = fwd.CloseWithContext(context.Background())
		if proxy != nil {
			_ = proxy.Close(context.Background())
		}
		cancelSess()
		_ = agent.Disconnect()
		return nil, err
	}

	sess := &Session{
		agent:   agent,
		forward: fwd,
		proxy:   proxy,
		public:  public,
		done:    fwd.Done(),
		cancel:  cancelSess,
		log:     cfg.Logger,
	}
	return sess, nil
}

func connectWithTimeout(ctx context.Context, agent n.Agent) error {
	result := make(chan error, 1)
	go func() { result <- agent.Connect(ctx) }()
	timer := time.NewTimer(ConnectTimeout)
	defer timer.Stop()
	select {
	case err := <-result:
		if err != nil {
			return mapConnectError(err)
		}
		return nil
	case <-timer.C:
		return fmt.Errorf("ngrok did not come online within %s — check the authtoken and network", ConnectTimeout)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func endpointOptions(p domain.PublishedServiceProfile) []n.EndpointOption {
	if p.NgrokDomainMode == domain.NgrokDomainExplicit {
		base := strings.TrimSpace(p.NgrokEndpointURL)
		if base != "" {
			return []n.EndpointOption{n.WithURL(base)}
		}
	}
	return nil
}

func upstreamForProfile(p domain.PublishedServiceProfile) (addr string, proxy *LocalProxy, err error) {
	origin := p.OriginURL()
	if p.ExposureScope == domain.ExposureWholeOrigin {
		return origin, nil, nil
	}
	allowed := p.PublicPath
	if allowed == "" {
		allowed = p.OriginPath
	}
	proxy, err = StartLocalProxy(origin, allowed, false)
	if err != nil {
		return "", nil, err
	}
	return proxy.ServeAddr(), proxy, nil
}

func confirmedPublicURL(edge *url.URL, p domain.PublishedServiceProfile) (string, error) {
	if edge == nil {
		return "", fmt.Errorf("ngrok did not return a public URL")
	}
	base := edge.Scheme + "://" + edge.Host
	pubPath := strings.TrimSpace(p.PublicPath)
	if pubPath == "" {
		pubPath = strings.TrimSpace(p.OriginPath)
	}
	if pubPath != "" {
		if !strings.HasPrefix(pubPath, "/") {
			pubPath = "/" + pubPath
		}
		base = strings.TrimRight(base, "/") + pubPath
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// PublicURL returns the confirmed HTTPS URL for copy/verify.
func (s *Session) PublicURL() string {
	if s == nil {
		return ""
	}
	return s.public
}

// Done is closed when the endpoint stops.
func (s *Session) Done() <-chan struct{} {
	if s == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return s.done
}

// Stop tears down the endpoint and agent.
func (s *Session) Stop(ctx context.Context) error {
	if s == nil {
		return nil
	}
	var err error
	s.stopOnce.Do(func() {
		if s.forward != nil {
			err = s.forward.CloseWithContext(ctx)
		}
		if s.proxy != nil {
			_ = s.proxy.Close(ctx)
		}
		if s.agent != nil {
			if derr := s.agent.Disconnect(); derr != nil && err == nil {
				err = derr
			}
		}
		if s.cancel != nil {
			s.cancel()
		}
	})
	return err
}

func mapConnectError(err error) error {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "authtoken"), strings.Contains(msg, "authentication"), strings.Contains(msg, "unauthorized"):
		return fmt.Errorf("ngrok authentication failed: %w", err)
	case strings.Contains(msg, "limit"), strings.Contains(msg, "quota"):
		return fmt.Errorf("ngrok account limit reached: %w", err)
	default:
		return fmt.Errorf("ngrok connect failed: %w", err)
	}
}

func mapForwardError(err error) error {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "already online"), strings.Contains(msg, "conflict"):
		return fmt.Errorf("ngrok domain unavailable or already in use: %w", err)
	default:
		return fmt.Errorf("ngrok forward failed: %w", err)
	}
}
