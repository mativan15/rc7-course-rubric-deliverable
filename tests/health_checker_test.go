package tests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"adaptivelb/internal/config"
	"adaptivelb/internal/health"
)

func testHealthCfg() config.HealthCheckConfig {
	return config.HealthCheckConfig{
		IntervalMS:        100,
		TimeoutMS:         2000,
		Method:            "GET",
		Path:              "/healthz",
		ExpectStatusMin:   200,
		ExpectStatusMax:   299,
	}
}

// Requirements 42–43, 74–76.

func TestReq42_NewCheckerNonNil(t *testing.T) {
	c := health.NewChecker(testHealthCfg())
	if c == nil {
		t.Fatal("nil checker")
	}
}

func TestReq43_IsHealthyFalseBeforeRunCompletesFirstCheck(t *testing.T) {
	c := health.NewChecker(testHealthCfg())
	if c.IsHealthy("any-id") {
		t.Fatal("expected unhealthy before first successful check")
	}
}

func TestReq74_HealthMarksUnhealthyOnBadNetworkOrTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := testHealthCfg()
	cfg.IntervalMS = 50
	cfg.TimeoutMS = 30
	chk := health.NewChecker(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go chk.Run(ctx, &http.Client{Timeout: time.Duration(cfg.TimeoutMS) * time.Millisecond}, []config.UpstreamConfig{
		{ID: "u1", TargetBaseURL: srv.URL},
	})

	time.Sleep(400 * time.Millisecond)
	if chk.IsHealthy("u1") {
		t.Fatal("expected unhealthy: health checks should time out against slow handler")
	}
}

func TestReq75_HealthUnhealthyWhenStatusOutsideRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg := testHealthCfg()
	cfg.IntervalMS = 50
	cfg.TimeoutMS = 2000
	chk := health.NewChecker(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go chk.Run(ctx, &http.Client{Timeout: time.Duration(cfg.TimeoutMS) * time.Millisecond}, []config.UpstreamConfig{
		{ID: "u1", TargetBaseURL: srv.URL},
	})

	waitUntil(t, 3*time.Second, func() bool {
		return !chk.IsHealthy("u1")
	})
}

func TestReq76_HealthHealthyWhenStatusInsideRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cfg := testHealthCfg()
	cfg.IntervalMS = 50
	cfg.TimeoutMS = 2000
	chk := health.NewChecker(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go chk.Run(ctx, &http.Client{Timeout: time.Duration(cfg.TimeoutMS) * time.Millisecond}, []config.UpstreamConfig{
		{ID: "u1", TargetBaseURL: srv.URL},
	})

	waitUntil(t, 3*time.Second, func() bool {
		return chk.IsHealthy("u1")
	})
}
