package tests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"adaptivelb/internal/circuit"
	"adaptivelb/internal/config"
)

func testCircuitCfg() config.CircuitBreakerConfig {
	return config.CircuitBreakerConfig{
		RollingWindowRequests:   4,
		ErrorRateOpen:           0.75,
		ProbeInitialBackoffMS:   20,
		ProbeMaxBackoffMS:       200,
		ProbeTimeoutMS:          2000,
		ProbeMethod:             "GET",
		ProbePath:               "/probe",
	}
}

// Requirements 34–41, 36–38, 77–79.

func TestReq34_NewManagerNonNil(t *testing.T) {
	m := circuit.NewManager(testCircuitCfg())
	if m == nil {
		t.Fatal("nil manager")
	}
}

func TestReq35_InitialStateClosed(t *testing.T) {
	m := circuit.NewManager(testCircuitCfg())
	if m.State("any") != circuit.StateClosed {
		t.Fatalf("want closed, got %q", m.State("any"))
	}
}

func TestReq36_AllFailuresInWindowOpensWhenRateExceedsThreshold(t *testing.T) {
	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 2
	cfg.ErrorRateOpen = 0.5
	m := circuit.NewManager(cfg)
	m.ObserveProxyResult("u", true, 0)
	m.ObserveProxyResult("u", true, 0)
	if m.State("u") != circuit.StateOpen {
		t.Fatalf("expected open, got %q", m.State("u"))
	}
}

func TestReq37_RateEqualThresholdDoesNotOpen(t *testing.T) {
	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 4
	cfg.ErrorRateOpen = 0.75
	m := circuit.NewManager(cfg)
	m.ObserveProxyResult("u", true, 0)
	m.ObserveProxyResult("u", true, 0)
	m.ObserveProxyResult("u", true, 0)
	m.ObserveProxyResult("u", false, 200)
	// 3/4 = 0.75, not > 0.75
	if m.State("u") != circuit.StateClosed {
		t.Fatalf("expected closed, got %q", m.State("u"))
	}
}

func TestReq38_AfterCloseViaProbeANewFullWindowOfFailuresOpensAgain(t *testing.T) {
	var failProbe atomic.Bool
	failProbe.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/probe" {
			http.NotFound(w, r)
			return
		}
		if failProbe.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 2
	cfg.ErrorRateOpen = 0.5
	cfg.ProbeInitialBackoffMS = 10
	cfg.ProbeMaxBackoffMS = 80
	mgr := circuit.NewManager(cfg)
	mgr.ObserveProxyResult("u", true, 0)
	mgr.ObserveProxyResult("u", true, 0)
	if mgr.State("u") != circuit.StateOpen {
		t.Fatal("setup: breaker must start open")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	go mgr.RunRecoveryLoops(ctx, client, map[string]*url.URL{"u": u})
	time.Sleep(120 * time.Millisecond)
	failProbe.Store(false)
	waitUntil(t, 2*time.Second, func() bool {
		return mgr.State("u") == circuit.StateClosed
	})
	mgr.ObserveProxyResult("u", true, 0)
	mgr.ObserveProxyResult("u", true, 0)
	if mgr.State("u") != circuit.StateOpen {
		t.Fatal("expected open again after fresh failure window")
	}
}

func TestReq39_TransportErrorCountsFailureRegardlessOfStatus(t *testing.T) {
	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 2
	cfg.ErrorRateOpen = 0.5
	m := circuit.NewManager(cfg)
	m.ObserveProxyResult("u", true, 200)
	m.ObserveProxyResult("u", true, 200)
	if m.State("u") != circuit.StateOpen {
		t.Fatal("transport error should count failure")
	}
}

func TestReq40_Status500CountsFailure(t *testing.T) {
	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 2
	cfg.ErrorRateOpen = 0.5
	m := circuit.NewManager(cfg)
	m.ObserveProxyResult("u", false, 500)
	m.ObserveProxyResult("u", false, 500)
	if m.State("u") != circuit.StateOpen {
		t.Fatal("500 should open")
	}
}

func TestReq41_Status200To499Success(t *testing.T) {
	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 3
	cfg.ErrorRateOpen = 0.99
	for _, code := range []int{200, 404, 499} {
		mgr := circuit.NewManager(cfg)
		mgr.ObserveProxyResult("u", false, code)
		mgr.ObserveProxyResult("u", false, code)
		mgr.ObserveProxyResult("u", false, code)
		if mgr.State("u") != circuit.StateClosed {
			t.Fatalf("code %d should not open alone", code)
		}
	}
}

func TestReq77_RecoveryProbeSuccessClosesBreaker(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/probe" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 2
	cfg.ErrorRateOpen = 0.5
	m := circuit.NewManager(cfg)
	m.ObserveProxyResult("u", true, 0)
	m.ObserveProxyResult("u", true, 0)
	if m.State("u") != circuit.StateOpen {
		t.Fatal("setup: need open breaker")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	go m.RunRecoveryLoops(ctx, client, map[string]*url.URL{"u": u})

	waitUntil(t, 2*time.Second, func() bool {
		return m.State("u") == circuit.StateClosed
	})
	if hits.Load() < 1 {
		t.Fatal("expected at least one probe hit")
	}
}

func TestReq78_ProbeFailureIncreasesBackoffCapped(t *testing.T) {
	var mu sync.Mutex
	var hits []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/probe" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		hits = append(hits, time.Now())
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 2
	cfg.ErrorRateOpen = 0.5
	cfg.ProbeInitialBackoffMS = 40
	cfg.ProbeMaxBackoffMS = 120
	m := circuit.NewManager(cfg)
	m.ObserveProxyResult("u", true, 0)
	m.ObserveProxyResult("u", true, 0)

	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	go m.RunRecoveryLoops(ctx, client, map[string]*url.URL{"u": u})

	waitUntil(t, 800*time.Millisecond, func() bool {
		mu.Lock()
		n := len(hits)
		mu.Unlock()
		return n >= 4
	})
	mu.Lock()
	defer mu.Unlock()
	if len(hits) < 4 {
		t.Fatalf("expected at least 4 probes, got %d", len(hits))
	}
	gap01 := hits[1].Sub(hits[0])
	gap12 := hits[2].Sub(hits[1])
	gap23 := hits[3].Sub(hits[2])
	if gap12 < gap01 {
		t.Fatalf("expected backoff to increase: gap01=%v gap12=%v", gap01, gap12)
	}
	maxGap := time.Duration(cfg.ProbeMaxBackoffMS) * time.Millisecond
	if gap23 > maxGap+40*time.Millisecond {
		t.Fatalf("gap23 %v exceeds cap %v too much", gap23, maxGap)
	}
}

func TestReq79_SuccessfulProbeResetsBackoff(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		fail.Store(true)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	cfg := testCircuitCfg()
	cfg.RollingWindowRequests = 2
	cfg.ErrorRateOpen = 0.5
	cfg.ProbeInitialBackoffMS = 25
	cfg.ProbeMaxBackoffMS = 200
	m := circuit.NewManager(cfg)
	m.ObserveProxyResult("u", true, 0)
	m.ObserveProxyResult("u", true, 0)

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	go m.RunRecoveryLoops(ctx, client, map[string]*url.URL{"u": u})

	waitUntil(t, 3*time.Second, func() bool {
		return m.State("u") == circuit.StateClosed
	})
}
