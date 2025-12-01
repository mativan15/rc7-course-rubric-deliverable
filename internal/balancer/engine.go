package balancer

import (
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// Engine holds per-upstream latency rings for weighted selection.
type Engine struct {
	mu    sync.Mutex
	win   int
	rings map[string][]time.Duration
}

// NewEngine returns an engine with ring capacity windowMax.
func NewEngine(windowMax int) *Engine {
	return &Engine{
		win:   windowMax,
		rings: make(map[string][]time.Duration),
	}
}

// RecordSuccessfulLatency appends one successful proxy latency sample (200–499, no transport error).
func (e *Engine) RecordSuccessfulLatency(upstreamID string, latency time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ring := e.rings[upstreamID]
	ring = append(ring, latency)
	if len(ring) > e.win {
		ring = ring[len(ring)-e.win:]
	}
	e.rings[upstreamID] = ring
}

// ComputeP99Millis returns p99_ms per spec for the upstream ring.
func (e *Engine) ComputeP99Millis(upstreamID string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	samples := e.rings[upstreamID]
	n := len(samples)
	if n == 0 {
		return 0
	}
	cp := make([]time.Duration, n)
	copy(cp, samples)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(math.Ceil(0.99*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx > n-1 {
		idx = n - 1
	}
	d := cp[idx]
	return int(math.Ceil(d.Seconds() * 1000))
}

// SelectUpstream picks the eligible upstream with max score; tie-break smallest id by strings.Compare.
func (e *Engine) SelectUpstream(eligibleIDs []string) (string, error) {
	if len(eligibleIDs) == 0 {
		return "", errors.New("no eligible upstream")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var best string
	var bestScore float64
	first := true
	for _, id := range eligibleIDs {
		p99 := e.p99MillisLocked(id)
		score := 1_000_000.0 / (1.0 + float64(p99))
		if first || score > bestScore || (score == bestScore && strings.Compare(id, best) < 0) {
			best = id
			bestScore = score
			first = false
		}
	}
	return best, nil
}

func (e *Engine) p99MillisLocked(upstreamID string) int {
	samples := e.rings[upstreamID]
	n := len(samples)
	if n == 0 {
		return 0
	}
	cp := make([]time.Duration, n)
	copy(cp, samples)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(math.Ceil(0.99*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx > n-1 {
		idx = n - 1
	}
	d := cp[idx]
	return int(math.Ceil(d.Seconds() * 1000))
}
