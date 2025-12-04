# Adaptive HTTP Load Balancer (Go)

## Description

Build a greenfield Go backend service that terminates inbound HTTP/1.1 on a proxy listener, forwards each request to exactly one upstream host from a configured pool, selects that upstream with a deterministic least-response-time policy derived from per-upstream latency percentiles and health and circuit state, maintains per-upstream circuit breakers with exponential-backoff recovery probes, runs active HTTP health checks on a fixed schedule, supports an admin-triggered drain that stops new assignments and removes an upstream after in-flight work completes within a grace period, and serves a read-only JSON metrics document on an admin listener. The service loads its static pool and tunables from a JSON configuration file passed on the command line.

## Current State

The repository contains no application code. You MUST create the full implementation under the directory layout in this document. Test files are out of scope for this prompt. You MUST treat this prompt as the single source of behavioral truth.

## Required Implementation

### Language, module, and dependencies

- You MUST use Go `1.22`.
- You MUST declare `module adaptivelb` in `go.mod` at the repository root. All internal imports MUST use the prefix `adaptivelb/` (for example `adaptivelb/internal/config`).
- You MUST implement the service using only the Go standard library: `bytes`, `context`, `encoding/json`, `errors`, `flag`, `io`, `log`, `math`, `net`, `net/http`, `net/http/httputil`, `net/url`, `os`, `os/signal`, `sort`, `strconv`, `strings`, `sync`, `time`.
- You MUST not import any module outside the Go standard library.

### Process and listeners

- You MUST provide one executable built from `cmd/adaptivelb/main.go`.
- The executable MUST accept a single required flag `-config` whose value is a filesystem path to a JSON file matching `config.RootConfig`.
- On startup failure (invalid flag, unreadable config, invalid config values, bind failure), the process MUST log a non-empty error message to standard error and exit with code `1`.
- On successful startup, the process MUST listen on two TCP addresses taken from configuration: `proxy_listen` and `admin_listen`, each a host:port string acceptable to `net.Listen("tcp", addr)`.
- The proxy listener MUST accept HTTP/1.1. You MUST support `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE` methods on arbitrary request paths. You MUST preserve the request method, path, query string, and body when forwarding.
- The admin listener MUST accept HTTP/1.1 only for the routes defined in this document. Any other path on the admin listener MUST respond with `404` and an empty body.

### Configuration file

- You MUST load configuration by calling `config.Load` with the `-config` path.
- Configuration MUST be JSON object `RootConfig` with these exact JSON field names and required semantics:
  - `proxy_listen` (string): bind address for the user-facing proxy.
  - `admin_listen` (string): bind address for admin and metrics.
  - `upstreams` (array of objects): non-empty. Each element MUST have `id` (string, unique across the array, non-empty UTF-8), `target_base_url` (string, absolute HTTP or HTTPS URL with scheme, host, optional port, no path, no query, no fragment; examples: `http://10.0.0.5:8080`, `https://svc.internal:443`).
  - `latency_window_max_samples` (integer): MUST be `>= 1`. Stores at most this many completed upstream round-trip latency samples per upstream.
  - `health_check` (object): `interval_ms` (integer `>= 100`), `timeout_ms` (integer `>= 1`), `method` (string, exactly `GET` or `HEAD`), `path` (string, MUST start with `/`), `expect_status_min` (integer `100-599`), `expect_status_max` (integer `100-599`, MUST be `>= expect_status_min`).
  - `circuit_breaker` (object): `rolling_window_requests` (integer `>= 2`), `error_rate_open` (number, strictly greater than `0` and strictly less than `1`), `probe_initial_backoff_ms` (integer `>= 1`), `probe_max_backoff_ms` (integer `>= probe_initial_backoff_ms`), `probe_timeout_ms` (integer `>= 1`), `probe_method` (string, exactly `GET`), `probe_path` (string, MUST start with `/`).
  - `drain_grace_ms` (integer `>= 0`): maximum time after drain is requested to wait for in-flight proxy requests targeting that upstream before force-removing it from the pool.

### Upstream request forwarding

- For each accepted proxy request, you MUST construct the outbound URL as: `target_base_url` of the chosen upstream with its path set to the incoming request URL path (including leading slash), preserving the incoming raw query string without re-encoding beyond what `net/url` requires for a valid URL.
- You MUST copy incoming header names and values to the outbound request. You MUST NOT forward the `Connection` header from the client. You MUST set `Host` on the outbound request to the host portion of the chosen upstream `target_base_url` (including port if present).
- You MUST read the full request body from the client before sending to the upstream when a body exists.
- You MUST record one observation per proxied attempt after the attempt finishes: upstream `id`, total round-trip duration from the moment the outbound request starts until the response headers are fully received from the upstream or the attempt fails without headers, HTTP status code if response headers arrived, and a boolean `transport_error` that is `true` when no HTTP response headers were received (timeout, connection failure, canceled context).
- Health-check and circuit-breaker probe requests MUST NOT be recorded in the latency percentile window used for load balancing.

### Deterministic weighted least-response-time selection

- Before each new proxy assignment, you MUST build the set of **eligible** upstreams: those present in the active pool, not in `draining` state, marked healthy by the active health checker, and whose circuit breaker state is not `open`.
- If the eligible set is empty, the proxy MUST respond `503` with body text exactly `no eligible upstream` and `Content-Type: text/plain; charset=utf-8`.
- Each upstream MUST maintain an ordered ring of the most recent `latency_window_max_samples` recorded latencies for successful proxy attempts only, where successful means `transport_error == false` and HTTP status code in the inclusive range `200`–`499`.
- Let `N` be the count of samples in that ring for an upstream. Define `p99_ms` as follows: if `N == 0`, `p99_ms = 0`. If `N >= 1`, sort a copy of the `N` samples ascending by duration. Let `idx = int(math.Ceil(0.99*float64(N))) - 1`. If `idx < 0`, set `idx = 0`. If `idx > N-1`, set `idx = N-1`. Let `d` be the duration at `idx`. Define `p99_ms = int(math.Ceil(d.Seconds() * 1000))`.
- Define `score = 1_000_000 / (1 + p99_ms)` as a floating-point value. You MUST select the single eligible upstream with the maximum `score`. If multiple eligible upstreams share the same maximum `score`, you MUST select the one whose `id` is smallest by Go’s `strings.Compare` on the UTF-8 strings.
- You MUST use this selection rule on every new proxy assignment.

### Active health checking

- For each upstream in the active pool (excluding fully removed upstreams), you MUST issue an outbound HTTP request every `health_check.interval_ms` milliseconds using `health_check.method` to the URL formed by resolving `health_check.path` against that upstream’s `target_base_url` (same host and scheme as `target_base_url`, path from config).
- Each check MUST use `health_check.timeout_ms` as the client timeout for that single request.
- An upstream MUST be marked **unhealthy** immediately when a check completes with a network error, a timeout, or an HTTP status code outside the inclusive range `health_check.expect_status_min` through `health_check.expect_status_max`.
- An upstream MUST be marked **healthy** when a check completes inside that status range with no transport error.
- The first state before any check completes MUST be **unhealthy** for a newly added upstream until one successful check marks it healthy.

### Per-upstream circuit breaker

- Each upstream MUST maintain a FIFO queue of the outcomes of the last `circuit_breaker.rolling_window_requests` proxied attempts (including failures). Each outcome is `failure` if `transport_error == true` OR HTTP status `>= 500`, else `success`.
- When the queue holds exactly `circuit_breaker.rolling_window_requests` entries, you MUST compute `rate = failure_count / rolling_window_requests` using floating-point division. If `rate > circuit_breaker.error_rate_open`, you MUST transition that upstream’s breaker to `open` immediately and clear the queue to empty.
- While `open`, you MUST NOT assign new proxy traffic to that upstream. Eligibility for selection MUST treat `open` as ineligible.
- While `open`, you MUST run recovery probes independent of user traffic on an interval defined by exponential backoff: start at `probe_initial_backoff_ms`, multiply by `2` after each failed probe, cap at `probe_max_backoff_ms`. A probe is `circuit_breaker.probe_method` to `probe_path` resolved against that upstream’s `target_base_url` with timeout `circuit_breaker.probe_timeout_ms`. A probe succeeds on transport success and HTTP status `200`–`299`. On success, you MUST transition the breaker to `closed`, reset backoff to `probe_initial_backoff_ms`, and clear the outcome queue. On failure, you MUST increase backoff as specified and remain `open`.
- When transitioning from `closed` to `open`, if the breaker was not already `open`, you MUST set the next probe delay to `probe_initial_backoff_ms` (no sleep before the first probe after opening beyond that initial delay schedule).
- You MUST expose breaker state in metrics as defined below.

### Draining and removal

- You MUST implement `POST /admin/v1/upstreams/{id}/drain` on the admin listener where `{id}` is a single path segment matching an existing upstream `id` in the loaded configuration’s original pool. The request body MUST be ignored.
- On first receipt for a given `id`, you MUST mark that upstream as draining, MUST stop selecting it for new proxy requests immediately, and MUST record `drain_started_unix_ms` in metrics as defined below.
- You MUST allow in-flight proxy requests already assigned to that upstream to complete normally up to `drain_grace_ms` milliseconds from `drain_started_unix_ms`.
- When no in-flight proxy requests remain for that upstream, you MUST remove it from the active pool immediately.
- If `drain_grace_ms` elapses and in-flight count is still positive, you MUST cancel those in-flight upstream contexts, respond to clients with `502` where applicable, and MUST remove the upstream from the active pool.
- After removal, subsequent calls to the same drain endpoint for that `id` MUST respond `404` with body exactly `unknown upstream` and `Content-Type: text/plain; charset=utf-8`.

### Metrics API

- You MUST implement `GET /admin/v1/metrics` on the admin listener. The response MUST be `200`, `Content-Type: application/json; charset=utf-8`, UTF-8 JSON object matching `metrics.Snapshot` in the Expected Interface section. Numeric fields MUST use JSON numbers. Arrays MUST list upstreams sorted ascending by `upstream_id` using `strings.Compare`.
- You MUST protect all reads and writes of metrics snapshot source data with a single `sync.Mutex` field owned by `Server` so HTTP handlers never observe torn field updates.

### Logging

- You MUST log to standard error at INFO granularity at minimum for: process start with both listen addresses, configuration load success, upstream removal after drain completes, circuit transitions to `open` and to `closed`. Log lines MUST be plain text.

### Concurrency

- You MUST support concurrent proxy connections. Shared maps MUST be protected. You MUST not hold locks across upstream network I/O.

## Expected Interface

### Executable entry

#### `cmd/adaptivelb/main.go`

Path: `cmd/adaptivelb/main.go`  
Name: `main`  
Type: function  
Input: none (process reads `os.Args`)  
Output: none (process terminates)  
Description: Defines required flag `-config` (string). Calls `config.Load`. Constructs `server.New`. Calls `Start` with a background context cancelled on `SIGINT` or `SIGTERM`. On error, writes to stderr and exits `1`. On normal shutdown, exits `0`.

---

### Configuration

#### `internal/config/config.go`

Path: `internal/config/config.go`  
Name: `RootConfig`  
Type: struct  
Input: n/a  
Output: n/a  
Description: JSON document root. Exported struct fields use JSON keys `proxy_listen`, `admin_listen`, `upstreams`, `latency_window_max_samples`, `health_check`, `circuit_breaker`, `drain_grace_ms`. Validation errors MUST be detectable via `Load`.

Path: `internal/config/config.go`  
Name: `UpstreamConfig`  
Type: struct  
Input: n/a  
Output: n/a  
Description: One element of `RootConfig.Upstreams`. Exported fields: `ID string \`json:"id"`,` TargetBaseURL string json:"target_base_url"`.

Path: `internal/config/config.go`  
Name: `HealthCheckConfig`  
Type: struct  
Input: n/a  
Output: n/a  
Description: Nested under `RootConfig` as JSON key `health_check`. Exported struct fields use JSON keys `interval_ms`, `timeout_ms`, `method`, `path`, `expect_status_min`, `expect_status_max`.

Path: `internal/config/config.go`  
Name: `CircuitBreakerConfig`  
Type: struct  
Input: n/a  
Output: n/a  
Description: Nested under `RootConfig` as JSON key `circuit_breaker`. Exported struct fields use JSON keys `rolling_window_requests`, `error_rate_open`, `probe_initial_backoff_ms`, `probe_max_backoff_ms`, `probe_timeout_ms`, `probe_method`, `probe_path`.

Path: `internal/config/config.go`  
Name: `Load`  
Type: function  
Input: `path string`  
Output: `(*RootConfig, error)`  
Description: Reads the file at `path`, unmarshals JSON into `RootConfig`, validates all constraints from Required Implementation, returns a non-nil error with non-empty message if any constraint fails.

---

### Metrics document

#### `internal/metrics/snapshot.go`

Path: `internal/metrics/snapshot.go`  
Name: `Snapshot`  
Type: struct  
Input: n/a  
Output: n/a  
Description: JSON object served by `GET /admin/v1/metrics`. Exported fields with exact JSON tags:

- `schema_version` (`int`, MUST always be `1`)
- `proxy_listen` (`string`)
- `admin_listen` (`string`)
- `now_unix_ms` (`int64`, Unix epoch milliseconds at generation time)
- `upstreams` (`[]UpstreamMetrics`)

Path: `internal/metrics/snapshot.go`  
Name: `UpstreamMetrics`  
Type: struct  
Input: n/a  
Output: n/a  
Description: Exported fields with JSON tags:

- `upstream_id` (`string`)
- `healthy` (`bool`)
- `circuit_state` (`string`, exactly `closed` when the breaker allows proxy traffic, exactly `open` when the breaker blocks new proxy traffic including while recovery probes run after an open)
- `in_flight` (`int`)
- `completed_total` (`int64`, total completed proxy attempts including failures)
- `success_total` (`int64`, completed attempts with no transport error and status `200`–`499`)
- `failure_total` (`int64`, `completed_total - success_total`)
- `draining` (`bool`)
- `drain_started_unix_ms` (`int64`, `0` when not draining)
- `latency_ms_p99` (`int`, computed with the same percentile rule as selection, based on successful samples only; `0` if `N==0`)
- `current_probe_backoff_ms` (`int`, meaningful when circuit `open`; `0` when `closed`)

---

### Balancer engine (test-visible selection and recording)

#### `internal/balancer/engine.go`

Path: `internal/balancer/engine.go`  
Name: `Engine`  
Type: struct  
Input: n/a  
Output: n/a  
Description: Holds per-upstream latency rings and receives observations. Safe for concurrent use.

Path: `internal/balancer/engine.go`  
Name: `NewEngine`  
Type: function  
Input: `windowMax int`  
Output: `*Engine`  
Description: Returns a non-nil engine. `windowMax` MUST equal `RootConfig.LatencyWindowMaxSamples` at runtime when constructed from configuration.

Path: `internal/balancer/engine.go`  
Name: `RecordSuccessfulLatency`  
Type: method  
Input: receiver `*Engine`, `upstreamID string`, `latency time.Duration`  
Output: none  
Description: Appends one successful latency sample for percentile computation following the success definition in Required Implementation. `upstreamID` MUST match configured ids.

Path: `internal/balancer/engine.go`  
Name: `ComputeP99Millis`  
Type: method  
Input: receiver `*Engine`, `upstreamID string`  
Output: `int`  
Description: Returns `p99_ms` exactly as defined in Required Implementation for that upstream’s current ring.

Path: `internal/balancer/engine.go`  
Name: `SelectUpstream`  
Type: method  
Input: receiver `*Engine`, `eligibleIDs []string`  
Output: `(string, error)`  
Description: If `len(eligibleIDs)==0`, returns a non-nil `error` with non-empty message and an empty `string`. Otherwise returns the selected upstream id using the max-score rule and tie-break on `id` among `eligibleIDs` only. The caller MUST pass only ids that are eligible per health and circuit and not draining when the set is non-empty.

---

### Circuit breaker manager

#### `internal/circuit/manager.go`

Path: `internal/circuit/manager.go`  
Name: `State`  
Type: named string type  
Input: n/a  
Output: n/a  
Description: Declares constants `StateClosed` and `StateOpen` with underlying string values `closed` and `open`.

Path: `internal/circuit/manager.go`  
Name: `Manager`  
Type: struct  
Input: n/a  
Output: n/a  
Description: Owns per-upstream breaker state and rolling outcome window per Required Implementation.

Path: `internal/circuit/manager.go`  
Name: `NewManager`  
Type: function  
Input: `cfg config.CircuitBreakerConfig`  
Output: `*Manager`  
Description: Constructs manager from validated configuration.

Path: `internal/circuit/manager.go`  
Name: `ObserveProxyResult`  
Type: method  
Input: receiver `*Manager`, `upstreamID string`, `transportError bool`, `statusCode int`  
Output: none  
Description: Records one proxied outcome, updates rolling window, opens breaker when rule triggers.

Path: `internal/circuit/manager.go`  
Name: `State`  
Type: method  
Input: receiver `*Manager`, `upstreamID string`  
Output: `State`  
Description: Returns current breaker state for metrics and selection.

Path: `internal/circuit/manager.go`  
Name: `RunRecoveryLoops`  
Type: method  
Input: receiver `*Manager`, `ctx context.Context`, `client *http.Client`, `baseURLByUpstreamID map[string]*url.URL`  
Output: none  
Description: Starts one goroutine per upstream in the map until `ctx` ends; performs exponential-backoff probes per Required Implementation using `client` for probe requests.

---

### Health checking

#### `internal/health/checker.go`

Path: `internal/health/checker.go`  
Name: `Checker`  
Type: struct  
Input: n/a  
Output: n/a  
Description: Maintains `healthy bool` per upstream id.

Path: `internal/health/checker.go`  
Name: `NewChecker`  
Type: function  
Input: `cfg config.HealthCheckConfig`  
Output: `*Checker`  
Description: Constructs checker.

Path: `internal/health/checker.go`  
Name: `Run`  
Type: method  
Input: receiver `*Checker`, `ctx context.Context`, `client *http.Client`, `upstreams []config.UpstreamConfig`  
Output: none  
Description: Polls each upstream on interval until `ctx` ends, updating health flags per Required Implementation.

Path: `internal/health/checker.go`  
Name: `IsHealthy`  
Type: method  
Input: receiver `*Checker`, `upstreamID string`  
Output: `bool`  
Description: Returns current health flag.

---

### HTTP server facade

#### `internal/server/server.go`

Path: `internal/server/server.go`  
Name: `Server`  
Type: struct  
Input: n/a  
Output: n/a  
Description: Owns proxy `http.Server`, admin `http.Server`, references to `balancer.Engine`, `circuit.Manager`, `health.Checker`, active upstream table, drain state, in-flight counters, and metrics aggregation.

Path: `internal/server/server.go`  
Name: `New`  
Type: function  
Input: `cfg *config.RootConfig`  
Output: `(*Server, error)`  
Description: Validates non-nil `cfg`, constructs dependencies, registers handlers, returns non-nil error on construction failure.

Path: `internal/server/server.go`  
Name: `Start`  
Type: method  
Input: receiver `*Server`, `ctx context.Context`  
Output: `error`  
Description: Starts admin and proxy listeners, starts health `Run` and circuit `RunRecoveryLoops`, blocks until `ctx` done, then shuts down both servers with a `5s` grace timeout using `http.Server.Shutdown`.

Path: `internal/server/server.go`  
Name: `ProxyAddr`  
Type: method  
Input: receiver `*Server`  
Output: `string`  
Description: Returns the bound proxy address in `host:port` form after listen succeeds; empty before start.

Path: `internal/server/server.go`  
Name: `AdminAddr`  
Type: method  
Input: receiver `*Server`  
Output: `string`  
Description: Returns the bound admin address in `host:port` form after listen succeeds; empty before start.

Path: `internal/server/server.go`  
Name: `MetricsSnapshot`  
Type: method  
Input: receiver `*Server`  
Output: `metrics.Snapshot`  
Description: Returns the current snapshot matching `GET /admin/v1/metrics` body semantics for use by tests without HTTP.

---

### Admin HTTP routes (contract for black-box tests)

#### Admin route: metrics

Path: `internal/server/server.go`  
Name: `GET /admin/v1/metrics`  
Type: API endpoint  
Input: HTTP `GET` request to `/admin/v1/metrics`  
Output: HTTP `200`, body JSON `metrics.Snapshot`  
Description: Returns current metrics. No authentication.

#### Admin route: drain

Path: `internal/server/server.go`  
Name: `POST /admin/v1/upstreams/{id}/drain`  
Type: API endpoint  
Input: path parameter `id` (single segment, no slashes)  
Output: HTTP `202` with empty body when accepted; `404` with plain text `unknown upstream` when id unknown or already fully removed  
Description: Triggers drain sequence per Required Implementation.

---

### Proxy HTTP behavior (contract for black-box tests)

Path: `internal/server/server.go`  
Name: `proxy listener default route`  
Type: API endpoint  
Input: Any supported method and path on `proxy_listen`  
Output: Upstream response status, headers, and body streamed when eligible upstream exists; `503` with plain text `no eligible upstream` when none  
Description: Forwards per Required Implementation and records observations into `circuit.Manager` and `balancer.Engine` as specified.

## Deliverables / Acceptance Criteria

- `go.mod` at repository root with module `adaptivelb` and `go 1.22`.
- All files listed in Expected Interface exist at those paths with exported names exactly as specified.
- `go build ./...` succeeds with zero third-party modules beyond the Go standard library.
- Running `go run ./cmd/adaptivelb -config <valid.json>` binds both listeners and serves `GET /admin/v1/metrics` on `admin_listen`.
- Behavioral rules in Required Implementation are satisfied exactly: selection math, health semantics, circuit opening rule using strict `> error_rate_open`, exponential backoff caps, drain timing, proxy forwarding header rules, and metrics JSON shape and field names.

