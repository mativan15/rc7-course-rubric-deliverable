package tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"adaptivelb/internal/metrics"
	"adaptivelb/internal/server"
)

func runBalancer(t *testing.T, jsonBody string) (*server.Server, context.CancelFunc) {
	t.Helper()
	cfg, err := loadConfigFromJSON(t, jsonBody)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.Start(ctx) }()
	waitUntil(t, 8*time.Second, func() bool {
		return srv.ProxyAddr() != "" && srv.AdminAddr() != ""
	})
	t.Cleanup(func() {
		cancel()
		time.Sleep(50 * time.Millisecond)
	})
	return srv, cancel
}

func adminBase(srv *server.Server) string {
	return "http://" + srv.AdminAddr()
}

func proxyBase(srv *server.Server) string {
	return "http://" + srv.ProxyAddr()
}

// metricsWire matches JSON keys from prompt7; used where we avoid coupling to Go struct member names beyond tags.
type metricsWire struct {
	Upstreams []struct {
		UpstreamID     string `json:"upstream_id"`
		CompletedTotal int64  `json:"completed_total"`
		LatencyMSP99   int    `json:"latency_ms_p99"`
		InFlight       int    `json:"in_flight"`
		Draining       bool   `json:"draining"`
	} `json:"upstreams"`
}

func fetchMetricsWire(t *testing.T, srv *server.Server) metricsWire {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, _, body := httpGet(t, ctx, adminBase(srv)+"/admin/v1/metrics")
	if code != http.StatusOK {
		t.Fatalf("metrics status %d", code)
	}
	var w metricsWire
	if err := json.Unmarshal(body, &w); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return w
}

func fetchMetricsJSON(t *testing.T, srv *server.Server) metrics.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, hdr, body := httpGet(t, ctx, adminBase(srv)+"/admin/v1/metrics")
	if code != http.StatusOK {
		t.Fatalf("metrics status %d body %s", code, string(body))
	}
	ct := hdr.Get("Content-Type")
	if !strings.Contains(ct, "application/json") || !strings.Contains(ct, "charset=utf-8") {
		t.Fatalf("Content-Type: got %q", ct)
	}
	var snap metrics.Snapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatalf("unmarshal metrics: %v", err)
	}
	return snap
}

func waitUpstreamHealthy(t *testing.T, srv *server.Server, upstreamID string) {
	t.Helper()
	waitUntil(t, 15*time.Second, func() bool {
		snap := fetchMetricsJSON(t, srv)
		for _, u := range snap.Upstreams {
			if u.UpstreamID == upstreamID {
				return u.Healthy
			}
		}
		return false
	})
}

// Requirements 44–46, 47–55, 56, 57–61, 62–66, 69–73, 71, 80.

func TestReq44_ServerNewWithValidConfigReturnsServer(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	cfg, err := loadConfigFromJSON(t, j)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if srv == nil {
		t.Fatal("nil server")
	}
}

func TestReq45_ServerNewNilConfigReturnsError(t *testing.T) {
	_, err := server.New(nil)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq69_ProxyAddrEmptyBeforeStartNonEmptyAfter(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	cfg, err := loadConfigFromJSON(t, j)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if srv.ProxyAddr() != "" {
		t.Fatal("expected empty ProxyAddr before Start")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Start(ctx) }()
	waitUntil(t, 8*time.Second, func() bool {
		return srv.ProxyAddr() != ""
	})
	if srv.ProxyAddr() == "" {
		t.Fatal("expected non-empty ProxyAddr after Start")
	}
}

func TestReq70_AdminAddrEmptyBeforeStartNonEmptyAfter(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	cfg, err := loadConfigFromJSON(t, j)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if srv.AdminAddr() != "" {
		t.Fatal("expected empty AdminAddr before Start")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Start(ctx) }()
	waitUntil(t, 8*time.Second, func() bool {
		return srv.AdminAddr() != ""
	})
	if srv.AdminAddr() == "" {
		t.Fatal("expected non-empty AdminAddr after Start")
	}
}

func TestReq46_47_48_49_MetricsEndpointBasics(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	snap := fetchMetricsJSON(t, srv)
	if snap.SchemaVersion != 1 {
		t.Fatalf("schema_version: %d", snap.SchemaVersion)
	}
	if snap.ProxyListen == "" || snap.AdminListen == "" {
		t.Fatal("listen fields must be non-empty strings")
	}
	if snap.NowUnixMS <= 0 {
		t.Fatal("now_unix_ms must be positive")
	}
}

func TestReq50_MetricsUpstreamsSortedByUpstreamID(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer a.Close()
	defer b.Close()
	j := twoUpstreamConfigJSON("127.0.0.1:0", "127.0.0.1:0", "zebra", a.URL, "alpha", b.URL)
	srv, _ := runBalancer(t, j)
	waitUntil(t, 15*time.Second, func() bool {
		s := fetchMetricsJSON(t, srv)
		return len(s.Upstreams) == 2 && s.Upstreams[0].Healthy && s.Upstreams[1].Healthy
	})
	snap := fetchMetricsJSON(t, srv)
	if len(snap.Upstreams) != 2 {
		t.Fatalf("want 2 upstreams, got %d", len(snap.Upstreams))
	}
	if snap.Upstreams[0].UpstreamID != "alpha" || snap.Upstreams[1].UpstreamID != "zebra" {
		t.Fatalf("sort order: got %+v", snap.Upstreams)
	}
}

func TestReq51_52_53_54_55_UpstreamMetricsFields(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, _, raw := httpGet(t, ctx, adminBase(srv)+"/admin/v1/metrics")
	if code != http.StatusOK {
		t.Fatal(code)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	required := []string{
		"schema_version", "proxy_listen", "admin_listen", "now_unix_ms", "upstreams",
	}
	for _, k := range required {
		if _, ok := obj[k]; !ok {
			t.Fatalf("missing top-level key %q", k)
		}
	}
	var ups []map[string]json.RawMessage
	if err := json.Unmarshal(obj["upstreams"], &ups); err != nil {
		t.Fatal(err)
	}
	if len(ups) != 1 {
		t.Fatalf("upstream count %d", len(ups))
	}
	u := ups[0]
	for _, k := range []string{
		"upstream_id", "healthy", "circuit_state", "in_flight", "completed_total",
		"success_total", "failure_total", "draining", "drain_started_unix_ms",
		"latency_ms_p99", "current_probe_backoff_ms",
	} {
		if _, ok := u[k]; !ok {
			t.Fatalf("missing upstream key %q", k)
		}
	}
	var cs string
	_ = json.Unmarshal(u["circuit_state"], &cs)
	if cs != "closed" && cs != "open" {
		t.Fatalf("circuit_state %q", cs)
	}
	var completed, success, failure int64
	_ = json.Unmarshal(u["completed_total"], &completed)
	_ = json.Unmarshal(u["success_total"], &success)
	_ = json.Unmarshal(u["failure_total"], &failure)
	if failure != completed-success {
		t.Fatalf("failure_total != completed-success: %d %d %d", failure, completed, success)
	}
	var draining bool
	var drainStarted int64
	_ = json.Unmarshal(u["draining"], &draining)
	_ = json.Unmarshal(u["drain_started_unix_ms"], &drainStarted)
	if !draining && drainStarted != 0 {
		t.Fatalf("drain_started_unix_ms must be 0 when not draining, got %d", drainStarted)
	}
	if cs == "closed" {
		var backoff int
		_ = json.Unmarshal(u["current_probe_backoff_ms"], &backoff)
		if backoff != 0 {
			t.Fatalf("backoff should be 0 when closed, got %d", backoff)
		}
	}
}

func TestReq56_ProxyNoEligibleReturns503(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUntil(t, 12*time.Second, func() bool {
		s := fetchMetricsJSON(t, srv)
		return len(s.Upstreams) == 1 && !s.Upstreams[0].Healthy
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, hdr, body := httpGet(t, ctx, proxyBase(srv)+"/x")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("status %d body %s", code, string(body))
	}
	if string(body) != "no eligible upstream" {
		t.Fatalf("body %q", string(body))
	}
	if ct := hdr.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type %q", ct)
	}
}

func TestReq57_ProxyPreservesMethodPathQuery(t *testing.T) {
	var sawPath, sawRaw string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath = r.URL.Path
		sawRaw = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, _, _ := httpGet(t, ctx, proxyBase(srv)+"/foo/bar?x=1&y=two")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if sawPath != "/foo/bar" {
		t.Fatalf("path %q", sawPath)
	}
	if !strings.Contains(sawRaw, "x=1") || !strings.Contains(sawRaw, "y=two") {
		t.Fatalf("query %q", sawRaw)
	}
}

func TestReq58_ProxyForwardsPOSTBody(t *testing.T) {
	var body []byte
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, proxyBase(srv)+"/post", strings.NewReader("payload-here"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if string(body) != "payload-here" {
		t.Fatalf("upstream body %q", string(body))
	}
}

func TestReq59_ProxyDoesNotForwardConnectionHeader(t *testing.T) {
	var connHdr string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connHdr = r.Header.Get("Connection")
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, proxyBase(srv)+"/h", nil)
	req.Header.Set("Connection", "xy-client-marker")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if connHdr == "xy-client-marker" {
		t.Fatal("Connection header from client must not be forwarded")
	}
}

func TestReq60_ProxySetsHostFromTargetBaseURL(t *testing.T) {
	var host string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host = r.Host
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpGet(t, ctx, proxyBase(srv)+"/")
	u := strings.TrimPrefix(up.URL, "http://")
	u = strings.TrimPrefix(u, "https://")
	if host != u {
		t.Fatalf("Host: got %q want %q", host, u)
	}
}

func TestReq61_ProxyReturnsUpstreamStatusCode(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(418)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, _, _ := httpGet(t, ctx, proxyBase(srv)+"/teapot")
	if code != 418 {
		t.Fatalf("got %d", code)
	}
}

func TestReq62_DrainValidUpstreamReturns202EmptyBody(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, _, body := httpPost(t, ctx, adminBase(srv)+"/admin/v1/upstreams/u1/drain", nil)
	if code != http.StatusAccepted {
		t.Fatalf("status %d body %q", code, string(body))
	}
	if len(body) != 0 {
		t.Fatalf("expected empty body, got %q", string(body))
	}
}

func TestReq63_DrainUnknownUpstream404(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, hdr, body := httpPost(t, ctx, adminBase(srv)+"/admin/v1/upstreams/nope/drain", nil)
	if code != http.StatusNotFound {
		t.Fatalf("status %d", code)
	}
	if string(body) != "unknown upstream" {
		t.Fatalf("body %q", string(body))
	}
	if ct := hdr.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type %q", ct)
	}
}

func TestReq64_AfterDrainUpstreamNotSelected(t *testing.T) {
	var bHits atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer a.Close()
	defer b.Close()
	j := twoUpstreamConfigJSON("127.0.0.1:0", "127.0.0.1:0", "a", a.URL, "b", b.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "a")
	waitUpstreamHealthy(t, srv, "b")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpPost(t, ctx, adminBase(srv)+"/admin/v1/upstreams/b/drain", nil)
	waitUntil(t, 15*time.Second, func() bool {
		s := fetchMetricsJSON(t, srv)
		for _, u := range s.Upstreams {
			if u.UpstreamID == "b" && u.Draining {
				return true
			}
		}
		return false
	})
	before := bHits.Load()
	for i := 0; i < 25; i++ {
		c2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
		httpGet(t, c2, proxyBase(srv)+"/r")
		cancel2()
	}
	after := bHits.Load()
	if after != before {
		t.Fatalf("drained upstream b still received traffic: before=%d after=%d", before, after)
	}
}

func TestReq65_AfterUpstreamRemovedDrainReturns404(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL),
		`"drain_grace_ms": 30000`, `"drain_grace_ms": 0`, 1)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpPost(t, ctx, adminBase(srv)+"/admin/v1/upstreams/u1/drain", nil)
	waitUntil(t, 30*time.Second, func() bool {
		ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
		code, _, body := httpPost(t, ctx2, adminBase(srv)+"/admin/v1/upstreams/u1/drain", nil)
		cancel2()
		return code == http.StatusNotFound && string(body) == "unknown upstream"
	})
}

func TestReq66_AdminUndefinedRoute404EmptyBody(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, _, body := httpGet(t, ctx, adminBase(srv)+"/admin/v1/undefined-route-xyz")
	if code != http.StatusNotFound {
		t.Fatalf("status %d", code)
	}
	if len(body) != 0 {
		t.Fatalf("expected empty body, got %q", string(body))
	}
}

func TestReq71_MetricsSnapshotMatchesHTTPEndpoint(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	viaMethod := srv.MetricsSnapshot()
	viaHTTP := fetchMetricsJSON(t, srv)
	viaMethod.NowUnixMS = 0
	viaHTTP.NowUnixMS = 0
	if !reflect.DeepEqual(viaMethod, viaHTTP) {
		t.Fatalf("MetricsSnapshot differs from GET /admin/v1/metrics: %#v vs %#v", viaMethod, viaHTTP)
	}
}

func TestReq72_HealthAndProbesDoNotPopulateBalancerLatencyWindow(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	time.Sleep(2 * time.Second)
	w := fetchMetricsWire(t, srv)
	if len(w.Upstreams) != 1 {
		t.Fatalf("upstream count %d", len(w.Upstreams))
	}
	u := w.Upstreams[0]
	if u.CompletedTotal != 0 {
		t.Fatalf("expected no completed proxy attempts, got %d", u.CompletedTotal)
	}
	if u.LatencyMSP99 != 0 {
		t.Fatalf("expected latency p99 0 without proxy traffic, got %d", u.LatencyMSP99)
	}
}

func TestReq73_OnlySuccessfulProxyLatenciesRecordedInRing(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer up.Close()
	j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")
	for i := 0; i < 15; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		httpGet(t, ctx, proxyBase(srv)+"/fail")
		cancel()
	}
	w := fetchMetricsWire(t, srv)
	if len(w.Upstreams) != 1 {
		t.Fatal("expected one upstream in metrics")
	}
	if w.Upstreams[0].LatencyMSP99 != 0 {
		t.Fatalf("p99 should stay 0 when no 200–499 successes, got %d", w.Upstreams[0].LatencyMSP99)
	}
}

func TestReq80_DrainGraceExpiresReturns502ToClient(t *testing.T) {
	block := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-block
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()
	defer close(block)
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", up.URL),
		`"drain_grace_ms": 30000`, `"drain_grace_ms": 250`, 1)
	srv, _ := runBalancer(t, j)
	waitUpstreamHealthy(t, srv, "u1")

	client := &http.Client{Timeout: 20 * time.Second}
	errCh := make(chan error, 1)
	statusCh := make(chan int, 1)
	go func() {
		req, err := http.NewRequest(http.MethodGet, proxyBase(srv)+"/slow", nil)
		if err != nil {
			errCh <- err
			return
		}
		resp, err := client.Do(req)
		if err != nil {
			errCh <- err
			return
		}
		defer resp.Body.Close()
		statusCh <- resp.StatusCode
	}()

	waitUntil(t, 2*time.Second, func() bool {
		w := fetchMetricsWire(t, srv)
		return len(w.Upstreams) == 1 && w.Upstreams[0].InFlight > 0
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpPost(t, ctx, adminBase(srv)+"/admin/v1/upstreams/u1/drain", nil)

	var status int
	select {
	case status = <-statusCh:
	case err := <-errCh:
		t.Fatalf("client error: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for client response")
	}
	if status != http.StatusBadGateway {
		t.Fatalf("expected 502 after drain grace, got %d", status)
	}
}
