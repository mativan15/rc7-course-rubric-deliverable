package health

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"

	"adaptivelb/internal/config"
)

// Checker maintains healthy bool per upstream id.
type Checker struct {
	cfg config.HealthCheckConfig
	mu  sync.RWMutex
	// healthy is false until first successful check completes for that id.
	healthy map[string]bool
	seenOK  map[string]bool
}

// NewChecker constructs a checker.
func NewChecker(cfg config.HealthCheckConfig) *Checker {
	return &Checker{
		cfg:     cfg,
		healthy: make(map[string]bool),
		seenOK:  make(map[string]bool),
	}
}

// Run polls each upstream on interval until ctx ends.
func (c *Checker) Run(ctx context.Context, client *http.Client, upstreams []config.UpstreamConfig) {
	ticker := time.NewTicker(time.Duration(c.cfg.IntervalMS) * time.Millisecond)
	defer ticker.Stop()
	c.checkAll(client, upstreams)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.checkAll(client, upstreams)
		}
	}
}

func (c *Checker) checkAll(client *http.Client, upstreams []config.UpstreamConfig) {
	for _, u := range upstreams {
		c.checkOne(client, u)
	}
}

func (c *Checker) checkOne(client *http.Client, u config.UpstreamConfig) {
	base, err := url.Parse(u.TargetBaseURL)
	if err != nil {
		c.setHealthy(u.ID, false)
		return
	}
	target := base.ResolveReference(&url.URL{Path: c.cfg.Path})
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.cfg.TimeoutMS)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, c.cfg.Method, target.String(), nil)
	if err != nil {
		c.setHealthy(u.ID, false)
		return
	}
	req.Host = base.Host
	resp, err := client.Do(req)
	if err != nil {
		c.setHealthy(u.ID, false)
		return
	}
	code := resp.StatusCode
	_ = resp.Body.Close()
	ok := code >= c.cfg.ExpectStatusMin && code <= c.cfg.ExpectStatusMax
	c.setHealthy(u.ID, ok)
}

func (c *Checker) setHealthy(id string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.seenOK[id] = true
		c.healthy[id] = true
		return
	}
	if !c.seenOK[id] {
		c.healthy[id] = false
		return
	}
	c.healthy[id] = false
}

// IsHealthy returns the current health flag (false before first successful check).
func (c *Checker) IsHealthy(upstreamID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.seenOK[upstreamID] {
		return false
	}
	return c.healthy[upstreamID]
}
