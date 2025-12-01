package circuit

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"adaptivelb/internal/config"
)

// State is the circuit breaker visibility state.
type State string

const (
	StateClosed State = "closed"
	StateOpen   State = "open"
)

type upstreamState struct {
	queue         []bool
	state         State
	probeBackoff  time.Duration
	initialBackoff time.Duration
	maxBackoff    time.Duration
}

// Manager owns per-upstream breaker state and rolling outcome window.
type Manager struct {
	cfg config.CircuitBreakerConfig
	mu  sync.Mutex
	up  map[string]*upstreamState
}

// NewManager constructs a manager from validated configuration.
func NewManager(cfg config.CircuitBreakerConfig) *Manager {
	return &Manager{
		cfg: cfg,
		up:  make(map[string]*upstreamState),
	}
}

func (m *Manager) getOrCreateLocked(id string) *upstreamState {
	s, ok := m.up[id]
	if !ok {
		s = &upstreamState{
			state:          StateClosed,
			initialBackoff: time.Duration(m.cfg.ProbeInitialBackoffMS) * time.Millisecond,
			maxBackoff:     time.Duration(m.cfg.ProbeMaxBackoffMS) * time.Millisecond,
			probeBackoff:   time.Duration(m.cfg.ProbeInitialBackoffMS) * time.Millisecond,
		}
		m.up[id] = s
	}
	return s
}

// ObserveProxyResult records one proxied outcome (failure if transport error or status >= 500).
func (m *Manager) ObserveProxyResult(upstreamID string, transportError bool, statusCode int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.getOrCreateLocked(upstreamID)
	if u.state == StateOpen {
		return
	}
	fail := transportError || statusCode >= 500
	u.queue = append(u.queue, fail)
	n := m.cfg.RollingWindowRequests
	if len(u.queue) < n {
		return
	}
	if len(u.queue) > n {
		u.queue = u.queue[len(u.queue)-n:]
	}
	if len(u.queue) != n {
		return
	}
	failures := 0
	for _, f := range u.queue {
		if f {
			failures++
		}
	}
	rate := float64(failures) / float64(n)
	if rate > m.cfg.ErrorRateOpen {
		wasOpen := u.state == StateOpen
		u.state = StateOpen
		u.queue = u.queue[:0]
		u.probeBackoff = u.initialBackoff
		if !wasOpen {
			log.Printf("circuit breaker open upstream=%s", upstreamID)
		}
	}
}

// State returns current breaker state for upstreamID (closed if unknown).
func (m *Manager) State(upstreamID string) State {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.up[upstreamID]
	if !ok {
		return StateClosed
	}
	return u.state
}

// CurrentProbeBackoffMS returns the current probe backoff in milliseconds when open; 0 when closed.
func (m *Manager) CurrentProbeBackoffMS(upstreamID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.up[upstreamID]
	if !ok || u.state != StateOpen {
		return 0
	}
	return int(u.probeBackoff / time.Millisecond)
}

func (m *Manager) onProbeSuccessLocked(upstreamID string, u *upstreamState) {
	u.state = StateClosed
	u.queue = u.queue[:0]
	u.probeBackoff = u.initialBackoff
	log.Printf("circuit breaker closed upstream=%s", upstreamID)
}

func (m *Manager) onProbeFailureLocked(u *upstreamState) {
	next := u.probeBackoff * 2
	if next > u.maxBackoff {
		next = u.maxBackoff
	}
	u.probeBackoff = next
}

// RunRecoveryLoops starts one goroutine per upstream in the map until ctx ends.
func (m *Manager) RunRecoveryLoops(ctx context.Context, client *http.Client, baseURLByUpstreamID map[string]*url.URL) {
	for id, base := range baseURLByUpstreamID {
		id, base := id, base
		go m.recoveryLoop(ctx, client, id, base)
	}
}

func (m *Manager) recoveryLoop(ctx context.Context, client *http.Client, upstreamID string, base *url.URL) {
	probeURL := base.ResolveReference(&url.URL{Path: m.cfg.ProbePath})
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		st := m.State(upstreamID)
		if st != StateOpen {
			select {
			case <-ctx.Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
			continue
		}
		var wait time.Duration
		m.mu.Lock()
		u := m.getOrCreateLocked(upstreamID)
		if u.state != StateOpen {
			m.mu.Unlock()
			continue
		}
		wait = u.probeBackoff
		m.mu.Unlock()

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		pctx, cancel := context.WithTimeout(ctx, time.Duration(m.cfg.ProbeTimeoutMS)*time.Millisecond)
		req, err := http.NewRequestWithContext(pctx, m.cfg.ProbeMethod, probeURL.String(), nil)
		if err != nil {
			cancel()
			m.mu.Lock()
			u2 := m.getOrCreateLocked(upstreamID)
			if u2.state == StateOpen {
				m.onProbeFailureLocked(u2)
			}
			m.mu.Unlock()
			continue
		}
		req.Host = base.Host
		resp, err := client.Do(req)
		cancel()
		success := false
		if err == nil && resp != nil {
			code := resp.StatusCode
			_ = resp.Body.Close()
			success = code >= 200 && code <= 299
		}

		m.mu.Lock()
		u3 := m.getOrCreateLocked(upstreamID)
		if u3.state != StateOpen {
			m.mu.Unlock()
			continue
		}
		if success {
			m.onProbeSuccessLocked(upstreamID, u3)
		} else {
			m.onProbeFailureLocked(u3)
		}
		m.mu.Unlock()
	}
}
