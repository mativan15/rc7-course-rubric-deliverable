package tests

import (
	"path/filepath"
	"strings"
	"testing"
)

// Requirements 3–24: config.Load (functional: real Load on temp JSON files).

func TestReq03_LoadValidJSONReturnsNonNilConfigAndNilError(t *testing.T) {
	jsonBody := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9")
	cfg, err := loadConfigFromJSON(t, jsonBody)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg == nil {
		t.Fatal("expected non-nil *RootConfig")
	}
}

func TestReq04_LoadNonexistentFileReturnsErrorWithMessage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "missing.json")
	cfg, err := loadConfigFromPath(t, p)
	if err == nil {
		t.Fatal("expected error")
	}
	if cfg != nil {
		t.Fatal("expected nil config")
	}
	if strings.TrimSpace(err.Error()) == "" {
		t.Fatal("expected non-empty error message")
	}
}

func TestReq05_LoadRejectsEmptyUpstreams(t *testing.T) {
	j := `{
  "proxy_listen": "127.0.0.1:0",
  "admin_listen": "127.0.0.1:0",
  "upstreams": [],
  "latency_window_max_samples": 10,
  "health_check": {"interval_ms": 100, "timeout_ms": 1, "method": "GET", "path": "/h", "expect_status_min": 200, "expect_status_max": 299},
  "circuit_breaker": {"rolling_window_requests": 2, "error_rate_open": 0.5, "probe_initial_backoff_ms": 1, "probe_max_backoff_ms": 1, "probe_timeout_ms": 1, "probe_method": "GET", "probe_path": "/p"},
  "drain_grace_ms": 0
}`
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error for empty upstreams")
	}
}

func TestReq06_LoadRejectsEmptyUpstreamID(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"u1"`, `""`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error for empty id")
	}
}

func TestReq07_LoadRejectsDuplicateUpstreamIDs(t *testing.T) {
	j := `{
  "proxy_listen": "127.0.0.1:0",
  "admin_listen": "127.0.0.1:0",
  "upstreams": [
    {"id": "same", "target_base_url": "http://127.0.0.1:1"},
    {"id": "same", "target_base_url": "http://127.0.0.1:2"}
  ],
  "latency_window_max_samples": 10,
  "health_check": {"interval_ms": 100, "timeout_ms": 1, "method": "GET", "path": "/h", "expect_status_min": 200, "expect_status_max": 299},
  "circuit_breaker": {"rolling_window_requests": 2, "error_rate_open": 0.5, "probe_initial_backoff_ms": 1, "probe_max_backoff_ms": 1, "probe_timeout_ms": 1, "probe_method": "GET", "probe_path": "/p"},
  "drain_grace_ms": 0
}`
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error for duplicate ids")
	}
}

func TestReq08_LoadRejectsTargetBaseURLWithPathQueryFragment(t *testing.T) {
	for _, u := range []string{
		"http://127.0.0.1:1/foo",
		"http://127.0.0.1:1?q=1",
		"http://127.0.0.1:1#x",
	} {
		j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", u)
		_, err := loadConfigFromJSON(t, j)
		if err == nil {
			t.Fatalf("expected error for url %q", u)
		}
	}
}

func TestReq09_LoadRejectsTargetBaseURLWithoutHTTPSScheme(t *testing.T) {
	for _, u := range []string{"ftp://127.0.0.1:1", "127.0.0.1:1", "/relative"} {
		j := validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", u)
		_, err := loadConfigFromJSON(t, j)
		if err == nil {
			t.Fatalf("expected error for url %q", u)
		}
	}
}

func TestReq10_LoadRejectsLatencyWindowMaxSamplesLessThanOne(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"latency_window_max_samples": 100`, `"latency_window_max_samples": 0`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq11_LoadRejectsHealthIntervalLessThan100(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"interval_ms": 100`, `"interval_ms": 99`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq12_LoadRejectsHealthTimeoutLessThanOne(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"timeout_ms": 2000`, `"timeout_ms": 0`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq13_LoadRejectsHealthMethodNotGETOrHEAD(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"method": "GET"`, `"method": "POST"`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq14_LoadRejectsHealthPathNotStartingWithSlash(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"path": "/healthz"`, `"path": "healthz"`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq15_LoadRejectsExpectStatusMaxLessThanMin(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"expect_status_max": 299`, `"expect_status_max": 199`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq16_LoadRejectsExpectStatusOutOfRange(t *testing.T) {
	j1 := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"expect_status_min": 200`, `"expect_status_min": 99`, 1)
	if _, err := loadConfigFromJSON(t, j1); err == nil {
		t.Fatal("expected error for min 99")
	}
	j2 := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"expect_status_max": 299`, `"expect_status_max": 600`, 1)
	if _, err := loadConfigFromJSON(t, j2); err == nil {
		t.Fatal("expected error for max 600")
	}
}

func TestReq17_LoadRejectsRollingWindowLessThan2(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"rolling_window_requests": 4`, `"rolling_window_requests": 1`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq18_LoadRejectsErrorRateOpenNotInZeroOne(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"error_rate_open": 0.75`, `"error_rate_open": 0`, 1)
	if _, err := loadConfigFromJSON(t, j); err == nil {
		t.Fatal("expected error for 0")
	}
	j2 := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"error_rate_open": 0.75`, `"error_rate_open": 1`, 1)
	if _, err := loadConfigFromJSON(t, j2); err == nil {
		t.Fatal("expected error for 1")
	}
}

func TestReq19_LoadRejectsProbeInitialBackoffLessThanOne(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"probe_initial_backoff_ms": 50`, `"probe_initial_backoff_ms": 0`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq20_LoadRejectsProbeMaxBackoffLessThanInitial(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"probe_max_backoff_ms": 200`, `"probe_max_backoff_ms": 10`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq21_LoadRejectsProbeTimeoutLessThanOne(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"probe_timeout_ms": 1000`, `"probe_timeout_ms": 0`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq22_LoadRejectsProbeMethodNotGET(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"probe_method": "GET"`, `"probe_method": "HEAD"`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq23_LoadRejectsProbePathWithoutLeadingSlash(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"probe_path": "/circuit-probe"`, `"probe_path": "circuit-probe"`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestReq24_LoadRejectsDrainGraceNegative(t *testing.T) {
	j := strings.Replace(validBaseConfigJSON("127.0.0.1:0", "127.0.0.1:0", "u1", "http://127.0.0.1:9"),
		`"drain_grace_ms": 30000`, `"drain_grace_ms": -1`, 1)
	_, err := loadConfigFromJSON(t, j)
	if err == nil {
		t.Fatal("expected error")
	}
}
