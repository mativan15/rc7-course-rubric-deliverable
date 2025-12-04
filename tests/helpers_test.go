package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"adaptivelb/internal/config"
)

func writeConfigFile(t *testing.T, dir, name, jsonBody string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(jsonBody), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return p
}

func loadConfigFromPath(t *testing.T, path string) (*config.RootConfig, error) {
	t.Helper()
	return config.Load(path)
}

func loadConfigFromJSON(t *testing.T, jsonBody string) (*config.RootConfig, error) {
	t.Helper()
	dir := t.TempDir()
	p := writeConfigFile(t, dir, "cfg.json", jsonBody)
	return config.Load(p)
}

func twoUpstreamConfigJSON(proxyListen, adminListen, id1, url1, id2, url2 string) string {
	return `{
  "proxy_listen": ` + jsonString(proxyListen) + `,
  "admin_listen": ` + jsonString(adminListen) + `,
  "upstreams": [
    {"id": ` + jsonString(id1) + `, "target_base_url": ` + jsonString(url1) + `},
    {"id": ` + jsonString(id2) + `, "target_base_url": ` + jsonString(url2) + `}
  ],
  "latency_window_max_samples": 100,
  "health_check": {
    "interval_ms": 100,
    "timeout_ms": 2000,
    "method": "GET",
    "path": "/healthz",
    "expect_status_min": 200,
    "expect_status_max": 299
  },
  "circuit_breaker": {
    "rolling_window_requests": 8,
    "error_rate_open": 0.9,
    "probe_initial_backoff_ms": 50,
    "probe_max_backoff_ms": 200,
    "probe_timeout_ms": 1000,
    "probe_method": "GET",
    "probe_path": "/circuit-probe"
  },
  "drain_grace_ms": 30000
}`
}

func validBaseConfigJSON(proxyListen, adminListen, upstreamID, targetBaseURL string) string {
	var b strings.Builder
	b.WriteString(`{
  "proxy_listen": `)
	b.WriteString(jsonString(proxyListen))
	b.WriteString(`,
  "admin_listen": `)
	b.WriteString(jsonString(adminListen))
	b.WriteString(`,
  "upstreams": [{"id": `)
	b.WriteString(jsonString(upstreamID))
	b.WriteString(`, "target_base_url": `)
	b.WriteString(jsonString(targetBaseURL))
	b.WriteString(`}],
  "latency_window_max_samples": 100,
  "health_check": {
    "interval_ms": 100,
    "timeout_ms": 2000,
    "method": "GET",
    "path": "/healthz",
    "expect_status_min": 200,
    "expect_status_max": 299
  },
  "circuit_breaker": {
    "rolling_window_requests": 4,
    "error_rate_open": 0.75,
    "probe_initial_backoff_ms": 50,
    "probe_max_backoff_ms": 200,
    "probe_timeout_ms": 1000,
    "probe_method": "GET",
    "probe_path": "/circuit-probe"
  },
  "drain_grace_ms": 30000
}`)
	return b.String()
}

func jsonString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func httpGet(t *testing.T, ctx context.Context, url string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, resp.Header, body
}

func httpPost(t *testing.T, ctx context.Context, url string, body io.Reader) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, resp.Header, b
}

func httpPostWithHeader(t *testing.T, ctx context.Context, url string, hdr http.Header, body []byte) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	rb, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, resp.Header, rb
}

func waitUntil(t *testing.T, deadline time.Duration, fn func() bool) {
	t.Helper()
	until := time.Now().Add(deadline)
	for time.Now().Before(until) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", deadline)
}
