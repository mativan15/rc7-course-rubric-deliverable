package tests

import (
	"math"
	"strings"
	"testing"
	"time"

	"adaptivelb/internal/balancer"
)

// Requirements 25–33, 73 (73 covered in server integration).

func TestReq25_NewEngineReturnsNonNil(t *testing.T) {
	e := balancer.NewEngine(10)
	if e == nil {
		t.Fatal("expected non-nil engine")
	}
}

func TestReq26_ComputeP99ZeroWithNoSamples(t *testing.T) {
	e := balancer.NewEngine(10)
	if v := e.ComputeP99Millis("u1"); v != 0 {
		t.Fatalf("p99: got %d want 0", v)
	}
}

func TestReq27_OneSampleP99IsCeilMs(t *testing.T) {
	e := balancer.NewEngine(10)
	d := 1234567 * time.Microsecond // ~1234.567ms
	e.RecordSuccessfulLatency("u1", d)
	want := int(math.Ceil(d.Seconds() * 1000))
	if got := e.ComputeP99Millis("u1"); got != want {
		t.Fatalf("p99: got %d want %d", got, want)
	}
}

func TestReq28_HundredSamplesP99Is99ms(t *testing.T) {
	e := balancer.NewEngine(100)
	for i := 1; i <= 100; i++ {
		e.RecordSuccessfulLatency("u1", time.Duration(i)*time.Millisecond)
	}
	n := 100
	idx := int(math.Ceil(0.99*float64(n))) - 1
	if idx != 98 {
		t.Fatalf("test setup idx: got %d want 98", idx)
	}
	if got := e.ComputeP99Millis("u1"); got != 99 {
		t.Fatalf("p99: got %d want 99", got)
	}
}

func TestReq29_RingEvictsOldestWhenExceedingWindow(t *testing.T) {
	e := balancer.NewEngine(3)
	e.RecordSuccessfulLatency("u1", 100*time.Millisecond)
	e.RecordSuccessfulLatency("u1", 1*time.Millisecond)
	e.RecordSuccessfulLatency("u1", 2*time.Millisecond)
	e.RecordSuccessfulLatency("u1", 3*time.Millisecond)
	// ring should be 1,2,3 ms — 100ms evicted
	if got := e.ComputeP99Millis("u1"); got != 3 {
		t.Fatalf("p99 after eviction: got %d want 3 (samples 1,2,3 ms)", got)
	}
}

func TestReq30_SelectUpstreamEmptyEligibleReturnsError(t *testing.T) {
	e := balancer.NewEngine(10)
	_, err := e.SelectUpstream(nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.TrimSpace(err.Error()) == "" {
		t.Fatal("expected non-empty error message")
	}
	_, err = e.SelectUpstream([]string{})
	if err == nil {
		t.Fatal("expected error for empty slice")
	}
}

func TestReq31_SelectUpstreamSingleReturnsThatID(t *testing.T) {
	e := balancer.NewEngine(10)
	id, err := e.SelectUpstream([]string{"only"})
	if err != nil {
		t.Fatal(err)
	}
	if id != "only" {
		t.Fatalf("got %q", id)
	}
}

func TestReq32_SelectUpstreamHighestScoreWins(t *testing.T) {
	e := balancer.NewEngine(50)
	for i := 0; i < 20; i++ {
		e.RecordSuccessfulLatency("slow", 80*time.Millisecond)
		e.RecordSuccessfulLatency("fast", 1*time.Millisecond)
	}
	id, err := e.SelectUpstream([]string{"slow", "fast"})
	if err != nil {
		t.Fatal(err)
	}
	if id != "fast" {
		t.Fatalf("expected fast (lower p99), got %q", id)
	}
}

func TestReq33_SelectUpstreamTieBreakSmallerID(t *testing.T) {
	e := balancer.NewEngine(20)
	for i := 0; i < 10; i++ {
		e.RecordSuccessfulLatency("a", 5*time.Millisecond)
		e.RecordSuccessfulLatency("b", 5*time.Millisecond)
	}
	id, err := e.SelectUpstream([]string{"b", "a"})
	if err != nil {
		t.Fatal(err)
	}
	if id != "a" {
		t.Fatalf("tie-break: got %q want a", id)
	}
}
