package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"adaptivelb/internal/balancer"
	"adaptivelb/internal/circuit"
	"adaptivelb/internal/config"
	"adaptivelb/internal/health"
	"adaptivelb/internal/metrics"
)

// Server owns proxy and admin HTTP servers and coordination state.
type Server struct {
	cfg *config.RootConfig

	engine  *balancer.Engine
	cb      *circuit.Manager
	checker *health.Checker

	mu sync.Mutex

	proxyAddr string
	adminAddr string

	originalUpstreamIDs map[string]struct{}
	active              map[string]*upstreamSlot

	proxyServer *http.Server
	adminServer *http.Server

	transport *http.Transport
	client    *http.Client

	completed map[string]int64
	success   map[string]int64
	inFlight  map[string]int

	drainRegs   map[string][]drainCancelReg
	nextDrainID uint64
}

type drainCancelReg struct {
	id      uint64
	cancel  context.CancelFunc
}

type upstreamSlot struct {
	cfg            config.UpstreamConfig
	base           *url.URL
	draining       bool
	drainStartedMS int64
}

// New validates cfg and constructs a Server.
func New(cfg *config.RootConfig) (*Server, error) {
	if cfg == nil {
		return nil, errors.New("nil config")
	}
	s := &Server{
		cfg:                 cfg,
		engine:              balancer.NewEngine(cfg.LatencyWindowMaxSamples),
		cb:                  circuit.NewManager(cfg.CircuitBreaker),
		checker:             health.NewChecker(cfg.HealthCheck),
		originalUpstreamIDs: make(map[string]struct{}),
		active:              make(map[string]*upstreamSlot),
		completed:           make(map[string]int64),
		success:             make(map[string]int64),
		inFlight:            make(map[string]int),
		drainRegs:           make(map[string][]drainCancelReg),
		transport: &http.Transport{
			Proxy:                 nil,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
	s.client = &http.Client{Transport: s.transport}

	for _, u := range cfg.Upstreams {
		s.originalUpstreamIDs[u.ID] = struct{}{}
		base, err := url.Parse(u.TargetBaseURL)
		if err != nil {
			return nil, err
		}
		s.active[u.ID] = &upstreamSlot{cfg: u, base: base}
	}

	s.adminServer = &http.Server{Handler: http.HandlerFunc(s.serveAdmin)}
	s.proxyServer = &http.Server{Handler: http.HandlerFunc(s.serveProxy)}

	return s, nil
}

// Start binds listeners, runs background workers, and blocks until ctx is done.
func (s *Server) Start(ctx context.Context) error {
	pl, err := net.Listen("tcp", s.cfg.ProxyListen)
	if err != nil {
		return err
	}
	al, err := net.Listen("tcp", s.cfg.AdminListen)
	if err != nil {
		_ = pl.Close()
		return err
	}

	s.mu.Lock()
	s.proxyAddr = pl.Addr().String()
	s.adminAddr = al.Addr().String()
	s.mu.Unlock()

	log.Printf("adaptivelb listening proxy=%s admin=%s", s.proxyAddr, s.adminAddr)

	healthClient := &http.Client{Timeout: time.Duration(s.cfg.HealthCheck.TimeoutMS) * time.Millisecond}
	probeClient := &http.Client{Timeout: time.Duration(s.cfg.CircuitBreaker.ProbeTimeoutMS) * time.Millisecond}

	go s.checker.Run(ctx, healthClient, s.cfg.Upstreams)

	baseURLs := make(map[string]*url.URL)
	for id, sl := range s.active {
		baseURLs[id] = sl.base
	}
	go s.cb.RunRecoveryLoops(ctx, probeClient, baseURLs)

	go func() {
		_ = s.adminServer.Serve(al)
	}()
	go func() {
		_ = s.proxyServer.Serve(pl)
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.adminServer.Shutdown(shutdownCtx)
	_ = s.proxyServer.Shutdown(shutdownCtx)
	_ = pl.Close()
	return nil
}

// ProxyAddr returns bound proxy address after Start; empty before.
func (s *Server) ProxyAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proxyAddr
}

// AdminAddr returns bound admin address after Start; empty before.
func (s *Server) AdminAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.adminAddr
}

// MetricsSnapshot returns the same semantics as GET /admin/v1/metrics.
func (s *Server) MetricsSnapshot() metrics.Snapshot {
	return s.buildSnapshot()
}

func (s *Server) buildSnapshot() metrics.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	ids := make([]string, 0, len(s.active))
	for id := range s.active {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return strings.Compare(ids[i], ids[j]) < 0 })

	upstreams := make([]metrics.UpstreamMetrics, 0, len(ids))
	for _, id := range ids {
		sl := s.active[id]
		cs := s.cb.State(id)
		csStr := string(cs)
		if csStr == "" {
			csStr = "closed"
		}
		drainStarted := int64(0)
		if sl.draining {
			drainStarted = sl.drainStartedMS
		}
		completed := s.completed[id]
		success := s.success[id]
		um := metrics.UpstreamMetrics{
			UpstreamID:            id,
			Healthy:               s.checker.IsHealthy(id),
			CircuitState:          csStr,
			InFlight:              s.inFlight[id],
			CompletedTotal:        completed,
			SuccessTotal:          success,
			FailureTotal:          completed - success,
			Draining:              sl.draining,
			DrainStartedUnixMS:    drainStarted,
			LatencyMSP99:          s.engine.ComputeP99Millis(id),
			CurrentProbeBackoffMS: s.cb.CurrentProbeBackoffMS(id),
		}
		if um.CircuitState == "closed" {
			um.CurrentProbeBackoffMS = 0
		}
		upstreams = append(upstreams, um)
	}

	return metrics.Snapshot{
		SchemaVersion: 1,
		ProxyListen:   s.cfg.ProxyListen,
		AdminListen:   s.cfg.AdminListen,
		NowUnixMS:     now,
		Upstreams:     upstreams,
	}
}

func (s *Server) serveAdmin(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/admin/v1/metrics" && r.Method == http.MethodGet:
		s.handleMetrics(w, r)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/admin/v1/upstreams/") && strings.HasSuffix(r.URL.Path, "/drain"):
		s.handleDrainPrefix(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	snap := s.buildSnapshot()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(snap)
}

func (s *Server) handleDrainPrefix(w http.ResponseWriter, r *http.Request) {
	prefix := strings.TrimPrefix(r.URL.Path, "/admin/v1/upstreams/")
	id := strings.TrimSuffix(prefix, "/drain")
	if id == "" || strings.Contains(id, "/") {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	s.mu.Lock()
	if _, known := s.originalUpstreamIDs[id]; !known {
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("unknown upstream"))
		return
	}
	sl, active := s.active[id]
	if !active {
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("unknown upstream"))
		return
	}
	if !sl.draining {
		sl.draining = true
		sl.drainStartedMS = time.Now().UnixMilli()
		grace := time.Duration(s.cfg.DrainGraceMS) * time.Millisecond
		if grace > 0 {
			go s.drainGraceTimer(id, grace)
		}
		go func(drainID string) {
			time.Sleep(15 * time.Millisecond)
			s.tryRemoveIfDrained(drainID)
		}(id)
	}
	s.mu.Unlock()

	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) drainGraceTimer(id string, grace time.Duration) {
	time.Sleep(grace)
	s.mu.Lock()
	sl, ok := s.active[id]
	if !ok || !sl.draining {
		s.mu.Unlock()
		return
	}
	regs := append([]drainCancelReg(nil), s.drainRegs[id]...)
	s.drainRegs[id] = nil
	var cancels []context.CancelFunc
	for _, r := range regs {
		cancels = append(cancels, r.cancel)
	}
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	time.Sleep(20 * time.Millisecond)
	s.tryRemoveIfDrained(id)
}

func (s *Server) tryRemoveIfDrained(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sl, ok := s.active[id]
	if !ok || !sl.draining {
		return
	}
	if s.inFlight[id] > 0 {
		return
	}
	delete(s.active, id)
	log.Printf("upstream removed after drain id=%s", id)
}

func (s *Server) registerDrainCancel(id string, cancel context.CancelFunc) uint64 {
	rid := atomic.AddUint64(&s.nextDrainID, 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drainRegs[id] = append(s.drainRegs[id], drainCancelReg{id: rid, cancel: cancel})
	return rid
}

func (s *Server) unregisterDrainCancel(upstreamID string, regID uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.drainRegs[upstreamID]
	for i, r := range list {
		if r.id == regID {
			s.drainRegs[upstreamID] = append(list[:i], list[i+1:]...)
			return
		}
	}
}

func (s *Server) serveProxy(w http.ResponseWriter, r *http.Request) {
	if !supportedMethod(r.Method) {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	const maxPickRetries = 64
	for attempt := 0; attempt < maxPickRetries; attempt++ {
		s.mu.Lock()
		eligible := make([]string, 0)
		for id, sl := range s.active {
			if sl.draining {
				continue
			}
			if !s.checker.IsHealthy(id) {
				continue
			}
			if s.cb.State(id) == circuit.StateOpen {
				continue
			}
			eligible = append(eligible, id)
		}
		s.mu.Unlock()

		if len(eligible) == 0 {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("no eligible upstream"))
			return
		}

		selected, err := s.engine.SelectUpstream(eligible)
		if err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("no eligible upstream"))
			return
		}

		s.mu.Lock()
		sl, ok := s.active[selected]
		if !ok || sl.draining {
			s.mu.Unlock()
			continue
		}
		s.inFlight[selected]++
		s.mu.Unlock()

		s.proxyOne(w, r, selected, sl)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte("no eligible upstream"))
}

func (s *Server) proxyOne(w http.ResponseWriter, r *http.Request, selected string, sl *upstreamSlot) {
	upCtx, upCancel := context.WithCancel(r.Context())
	defer upCancel()
	regID := s.registerDrainCancel(selected, upCancel)
	defer s.unregisterDrainCancel(selected, regID)

	defer func() {
		s.mu.Lock()
		s.inFlight[selected]--
		if s.inFlight[selected] < 0 {
			s.inFlight[selected] = 0
		}
		s.mu.Unlock()
		s.tryRemoveIfDrained(selected)
	}()

	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			s.recordAttempt(selected, true, 0, 0)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_ = r.Body.Close()
	}

	target := sl.base.ResolveReference(&url.URL{Path: r.URL.Path, RawQuery: r.URL.RawQuery})
	outReq, err := http.NewRequestWithContext(upCtx, r.Method, target.String(), strings.NewReader(string(body)))
	if err != nil {
		s.recordAttempt(selected, true, 0, 0)
		http.Error(w, "bad gateway", http.StatusBadGateway)
		return
	}

	for k, vals := range r.Header {
		if strings.EqualFold(k, "Connection") {
			continue
		}
		for _, v := range vals {
			outReq.Header.Add(k, v)
		}
	}
	outReq.Host = sl.base.Host
	outReq.ContentLength = int64(len(body))

	start := time.Now()
	resp, err := s.transport.RoundTrip(outReq)
	latency := time.Since(start)

	transportErr := err != nil
	statusCode := 0
	if resp != nil {
		statusCode = resp.StatusCode
	}

	if err != nil {
		s.recordAttempt(selected, true, statusCode, latency)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		http.Error(w, "bad gateway", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	s.recordAttempt(selected, transportErr, statusCode, latency)

	for k, vals := range resp.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (s *Server) recordAttempt(upstreamID string, transportError bool, statusCode int, latency time.Duration) {
	s.cb.ObserveProxyResult(upstreamID, transportError, statusCode)
	s.mu.Lock()
	s.completed[upstreamID]++
	if !transportError && statusCode >= 200 && statusCode <= 499 {
		s.success[upstreamID]++
	}
	s.mu.Unlock()
	if !transportError && statusCode >= 200 && statusCode <= 499 {
		s.engine.RecordSuccessfulLatency(upstreamID, latency)
	}
}

func supportedMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func init() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags)
}
