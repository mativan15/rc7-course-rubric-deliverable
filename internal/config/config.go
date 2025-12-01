package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// RootConfig is the JSON document root for service configuration.
type RootConfig struct {
	ProxyListen              string               `json:"proxy_listen"`
	AdminListen              string               `json:"admin_listen"`
	Upstreams                []UpstreamConfig     `json:"upstreams"`
	LatencyWindowMaxSamples  int                  `json:"latency_window_max_samples"`
	HealthCheck              HealthCheckConfig    `json:"health_check"`
	CircuitBreaker           CircuitBreakerConfig `json:"circuit_breaker"`
	DrainGraceMS             int                  `json:"drain_grace_ms"`
}

// UpstreamConfig is one element of RootConfig.Upstreams.
type UpstreamConfig struct {
	ID            string `json:"id"`
	TargetBaseURL string `json:"target_base_url"`
}

// HealthCheckConfig is nested under RootConfig as health_check.
type HealthCheckConfig struct {
	IntervalMS        int    `json:"interval_ms"`
	TimeoutMS         int    `json:"timeout_ms"`
	Method            string `json:"method"`
	Path              string `json:"path"`
	ExpectStatusMin   int    `json:"expect_status_min"`
	ExpectStatusMax   int    `json:"expect_status_max"`
}

// CircuitBreakerConfig is nested under RootConfig as circuit_breaker.
type CircuitBreakerConfig struct {
	RollingWindowRequests   int     `json:"rolling_window_requests"`
	ErrorRateOpen           float64 `json:"error_rate_open"`
	ProbeInitialBackoffMS   int     `json:"probe_initial_backoff_ms"`
	ProbeMaxBackoffMS       int     `json:"probe_max_backoff_ms"`
	ProbeTimeoutMS          int     `json:"probe_timeout_ms"`
	ProbeMethod             string  `json:"probe_method"`
	ProbePath               string  `json:"probe_path"`
}

// Load reads and validates configuration from path.
func Load(path string) (*RootConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg RootConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config json: %w", err)
	}
	if err := validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func validate(cfg *RootConfig) error {
	if cfg == nil {
		return errors.New("config is nil")
	}
	if strings.TrimSpace(cfg.ProxyListen) == "" {
		return errors.New("proxy_listen is required")
	}
	if strings.TrimSpace(cfg.AdminListen) == "" {
		return errors.New("admin_listen is required")
	}
	if len(cfg.Upstreams) == 0 {
		return errors.New("upstreams must be non-empty")
	}
	seen := make(map[string]struct{})
	for _, u := range cfg.Upstreams {
		if strings.TrimSpace(u.ID) == "" {
			return errors.New("upstream id must be non-empty")
		}
		if _, dup := seen[u.ID]; dup {
			return fmt.Errorf("duplicate upstream id %q", u.ID)
		}
		seen[u.ID] = struct{}{}
		if err := validateTargetBaseURL(u.TargetBaseURL); err != nil {
			return fmt.Errorf("upstream %q: %w", u.ID, err)
		}
	}
	if cfg.LatencyWindowMaxSamples < 1 {
		return errors.New("latency_window_max_samples must be >= 1")
	}
	hc := cfg.HealthCheck
	if hc.IntervalMS < 100 {
		return errors.New("health_check.interval_ms must be >= 100")
	}
	if hc.TimeoutMS < 1 {
		return errors.New("health_check.timeout_ms must be >= 1")
	}
	if hc.Method != "GET" && hc.Method != "HEAD" {
		return errors.New("health_check.method must be GET or HEAD")
	}
	if !strings.HasPrefix(hc.Path, "/") {
		return errors.New("health_check.path must start with /")
	}
	if hc.ExpectStatusMin < 100 || hc.ExpectStatusMin > 599 {
		return errors.New("health_check.expect_status_min must be 100–599")
	}
	if hc.ExpectStatusMax < 100 || hc.ExpectStatusMax > 599 {
		return errors.New("health_check.expect_status_max must be 100–599")
	}
	if hc.ExpectStatusMax < hc.ExpectStatusMin {
		return errors.New("health_check.expect_status_max must be >= expect_status_min")
	}
	cb := cfg.CircuitBreaker
	if cb.RollingWindowRequests < 2 {
		return errors.New("circuit_breaker.rolling_window_requests must be >= 2")
	}
	if cb.ErrorRateOpen <= 0 || cb.ErrorRateOpen >= 1 {
		return errors.New("circuit_breaker.error_rate_open must be strictly between 0 and 1")
	}
	if cb.ProbeInitialBackoffMS < 1 {
		return errors.New("circuit_breaker.probe_initial_backoff_ms must be >= 1")
	}
	if cb.ProbeMaxBackoffMS < cb.ProbeInitialBackoffMS {
		return errors.New("circuit_breaker.probe_max_backoff_ms must be >= probe_initial_backoff_ms")
	}
	if cb.ProbeTimeoutMS < 1 {
		return errors.New("circuit_breaker.probe_timeout_ms must be >= 1")
	}
	if cb.ProbeMethod != "GET" {
		return errors.New("circuit_breaker.probe_method must be GET")
	}
	if !strings.HasPrefix(cb.ProbePath, "/") {
		return errors.New("circuit_breaker.probe_path must start with /")
	}
	if cfg.DrainGraceMS < 0 {
		return errors.New("drain_grace_ms must be >= 0")
	}
	return nil
}

func validateTargetBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("target_base_url parse: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("target_base_url must use http or https scheme")
	}
	if u.Host == "" {
		return errors.New("target_base_url must include host")
	}
	if u.Fragment != "" {
		return errors.New("target_base_url must not include fragment")
	}
	if u.RawQuery != "" {
		return errors.New("target_base_url must not include query")
	}
	path := u.EscapedPath()
	if path != "" && path != "/" {
		return errors.New("target_base_url must not include path")
	}
	return nil
}
