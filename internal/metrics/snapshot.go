package metrics

// Snapshot is the JSON document served by GET /admin/v1/metrics.
type Snapshot struct {
	SchemaVersion int               `json:"schema_version"`
	ProxyListen   string            `json:"proxy_listen"`
	AdminListen   string            `json:"admin_listen"`
	NowUnixMS     int64             `json:"now_unix_ms"`
	Upstreams     []UpstreamMetrics `json:"upstreams"`
}

// UpstreamMetrics is one row in the metrics upstreams array.
type UpstreamMetrics struct {
	UpstreamID            string `json:"upstream_id"`
	Healthy               bool   `json:"healthy"`
	CircuitState          string `json:"circuit_state"`
	InFlight              int    `json:"in_flight"`
	CompletedTotal        int64  `json:"completed_total"`
	SuccessTotal          int64  `json:"success_total"`
	FailureTotal          int64  `json:"failure_total"`
	Draining              bool   `json:"draining"`
	DrainStartedUnixMS    int64  `json:"drain_started_unix_ms"`
	LatencyMSP99          int    `json:"latency_ms_p99"`
	CurrentProbeBackoffMS int    `json:"current_probe_backoff_ms"`
}
