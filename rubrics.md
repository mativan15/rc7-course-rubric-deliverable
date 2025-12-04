# Rubrics: Adaptive HTTP Load Balancer (RC7)

This rubric set evaluates a **strong implementation response** to `prompt7.md`. Each criterion is **atomic** (one independently scorable behavior), **positively phrased**, and **verifiable** from code, logs, and process exit behavior. Operational details are **self-contained** in each row where needed for objective grading.

**Weights:** **5** = Mandatory · **3** = Important · **1** = Nice to have (only these weights are used).

**Dimensions:** Instruction Following · Code Correctness

**Criterion count:** **56** (expanded beyond a minimal cap to satisfy decomposition feedback: bundled rubrics were split so partial implementations cannot receive ambiguous half-credit on a single row).

---

## Summary table

| ID | W | Dim | Criterion |
|----|---|-----|-----------|
| R01 | 5 | Instruction Following | After both proxy and admin TCP listeners have successfully bound, the service emits at least one non-empty INFO-level plain-text log line to standard error indicating startup (post-bind success). |
| R02 | 5 | Instruction Following | The startup logging output on standard error includes **both** bound listen addresses (proxy and admin) as substrings in `host:port` form (same log line or separate lines). |
| R03 | 5 | Instruction Following | When configuration loading succeeds (`config.Load` returns a non-nil `*RootConfig` and nil error), the program writes at least one non-empty plain-text INFO log line to standard error indicating configuration load success (exact wording flexible). |
| R04 | 5 | Instruction Following | When an upstream is removed from the set eligible for future proxy assignments after drain completes—either because in-flight proxied requests reached zero before the drain grace deadline, or because the grace deadline elapsed and remaining in-flight proxied requests were canceled—the program writes at least one non-empty plain-text INFO log line to standard error that includes that upstream’s id. |
| R05 | 5 | Instruction Following | When a circuit breaker transitions from **closed to open**, an INFO log line to standard error is emitted that includes the upstream id and indicates the new state is open (wording flexible; additional text allowed). |
| R06 | 5 | Instruction Following | When a circuit breaker transitions from **open to closed**, an INFO log line to standard error is emitted that includes the upstream id and indicates the new state is closed (wording flexible; additional text allowed). |
| R07 | 5 | Code Correctness | All reads and writes of in-memory fields used to build the metrics snapshot are synchronized so HTTP handlers and `MetricsSnapshot()` never observe partially updated (torn) data; a `Server`-owned `sync.Mutex` / `sync.RWMutex` or an equivalent mechanism is acceptable. |
| R08 | 5 | Code Correctness | Locks that guard shared upstream membership/eligibility state or metrics counters are not held across blocking upstream network I/O (`Client.Do` / `RoundTrip`, waiting for response headers, reading response bodies). |
| R09 | 5 | Code Correctness | For proxied attempts where upstream **HTTP response headers are received**, the recorded round-trip duration is measured from immediately before the outbound request send (`Do` / `RoundTrip`) until response headers are fully available to the proxy. |
| R10 | 5 | Code Correctness | For proxied attempts where **no** upstream HTTP response headers are received (transport failure), the recorded round-trip duration is measured from immediately before the outbound request send (`Do` / `RoundTrip`) until the attempt ends without headers. |
| R11 | 5 | Code Correctness | For each proxied attempt, the recorded `transport_error` flag is **true** if and only if no upstream HTTP response headers were received. |
| R12 | 5 | Code Correctness | For each proxied attempt where upstream HTTP response headers **were** received (`transport_error == false`), the observation records the upstream HTTP status code. |
| R13 | 5 | Code Correctness | When `Start(ctx)` is canceled, the **proxy** `http.Server` is shut down using `http.Server.Shutdown` (graceful shutdown, not `Close`). |
| R14 | 5 | Code Correctness | When `Start(ctx)` is canceled, the **admin** `http.Server` is shut down using `http.Server.Shutdown` (graceful shutdown, not `Close`). |
| R15 | 5 | Instruction Following | Server shutdown triggered by context cancellation uses a **5-second** grace period for `Shutdown` operations (e.g. `context.WithTimeout` with `5 * time.Second`). |
| R16 | 3 | Code Correctness | Health-check goroutines observe `Start`’s context and stop scheduling or issuing **new** health-check HTTP requests after that context is canceled. |
| R17 | 3 | Code Correctness | Health-check goroutines exit their run loops promptly after `Start`’s context is canceled (no indefinite blocking or livelock). |
| R18 | 3 | Code Correctness | Circuit-breaker recovery-probe goroutines observe `Start`’s context and stop scheduling or issuing **new** probe HTTP requests after that context is canceled. |
| R19 | 3 | Code Correctness | Circuit-breaker recovery-probe goroutines exit their run loops promptly after `Start`’s context is canceled (no indefinite blocking or livelock). |
| R20 | 3 | Instruction Following | The `main` program registers handling for `SIGINT` and `SIGTERM` such that receiving either signal cancels the context supplied to `Server.Start`, beginning shutdown and allowing `Start` to return. |
| R21 | 3 | Instruction Following | If startup fails because the `-config` flag is missing or invalid, the process logs a non-empty error message to standard error and exits with code `1`. |
| R22 | 3 | Instruction Following | If startup fails because the config file at the `-config` path is unreadable, the process logs a non-empty error message to standard error and exits with code `1`. |
| R23 | 3 | Instruction Following | If startup fails because `config.Load` returns a non-nil error (validation failure), the process logs a non-empty error message to standard error and exits with code `1`. |
| R24 | 3 | Instruction Following | If startup fails because binding either the proxy or the admin TCP listener fails, the process logs a non-empty error message to standard error and exits with code `1`. |
| R25 | 3 | Instruction Following | When shutdown is initiated by `SIGINT` or `SIGTERM` (signal-driven context cancellation), the process terminates with exit code `0`. |
| R26 | 3 | Instruction Following | The `main` program treats `Start` returning `nil` or a cancellation-related error consistent with normal graceful shutdown as a **successful** shutdown path (does not map that outcome to exit code `1`). |
| R27 | 3 | Instruction Following | The handler for `POST /admin/v1/upstreams/{id}/drain` determines drain behavior only from the path segment `id` and internal server state, not from reading or interpreting the request body. |
| R28 | 3 | Code Correctness | State used for drain grace and removal counts only in-flight **proxied** client requests (increment when assigned, decrement when the proxy attempt completes); health checks and circuit probes do not modify that state. |
| R29 | 5 | Instruction Following | The repository defines `cmd/adaptivelb/main.go` containing an exported `main` function as the program entry point. |
| R30 | 5 | Instruction Following | `internal/config/config.go` defines exported struct type `RootConfig` with JSON tags exactly: `proxy_listen`, `admin_listen`, `upstreams`, `latency_window_max_samples`, `health_check`, `circuit_breaker`, `drain_grace_ms`. |
| R31 | 5 | Instruction Following | `internal/config/config.go` defines exported struct type `UpstreamConfig` with fields `ID` tagged `json:"id"` and `TargetBaseURL` tagged `json:"target_base_url"`. |
| R32 | 5 | Instruction Following | `internal/config/config.go` defines exported struct type `HealthCheckConfig` with JSON tags: `interval_ms`, `timeout_ms`, `method`, `path`, `expect_status_min`, `expect_status_max`. |
| R33 | 5 | Instruction Following | `internal/config/config.go` defines exported struct type `CircuitBreakerConfig` with JSON tags: `rolling_window_requests`, `error_rate_open`, `probe_initial_backoff_ms`, `probe_max_backoff_ms`, `probe_timeout_ms`, `probe_method`, `probe_path`. |
| R34 | 5 | Instruction Following | `internal/config/config.go` defines exported function `Load(path string) (*RootConfig, error)`. |
| R35 | 5 | Instruction Following | `internal/metrics/snapshot.go` defines exported struct type `Snapshot` with JSON tags: `schema_version`, `proxy_listen`, `admin_listen`, `now_unix_ms`, `upstreams`. |
| R36 | 5 | Instruction Following | `internal/metrics/snapshot.go` defines exported struct type `UpstreamMetrics` with JSON tags: `upstream_id`, `healthy`, `circuit_state`, `in_flight`, `completed_total`, `success_total`, `failure_total`, `draining`, `drain_started_unix_ms`, `latency_ms_p99`, `current_probe_backoff_ms`. |
| R37 | 5 | Instruction Following | `internal/balancer/engine.go` defines exported type `Engine` and exported function `NewEngine(windowMax int) *Engine`. |
| R38 | 5 | Instruction Following | `internal/balancer/engine.go` defines method `(*Engine) RecordSuccessfulLatency(upstreamID string, latency time.Duration)`. |
| R39 | 5 | Instruction Following | `internal/balancer/engine.go` defines method `(*Engine) ComputeP99Millis(upstreamID string) int`. |
| R40 | 5 | Instruction Following | `internal/balancer/engine.go` defines method `(*Engine) SelectUpstream(eligibleIDs []string) (string, error)`. |
| R41 | 5 | Instruction Following | `internal/circuit/manager.go` defines named string type `State` and constants `StateClosed` with underlying value `closed` and `StateOpen` with underlying value `open`. |
| R42 | 5 | Instruction Following | `internal/circuit/manager.go` defines exported type `Manager` and exported function `NewManager(cfg config.CircuitBreakerConfig) *Manager`. |
| R43 | 5 | Instruction Following | `internal/circuit/manager.go` defines method `(*Manager) ObserveProxyResult(upstreamID string, transportError bool, statusCode int)`. |
| R44 | 5 | Instruction Following | `internal/circuit/manager.go` defines method `(*Manager) State(upstreamID string) State`. |
| R45 | 5 | Instruction Following | `internal/circuit/manager.go` defines method `(*Manager) RunRecoveryLoops(ctx context.Context, client *http.Client, baseURLByUpstreamID map[string]*url.URL)`. |
| R46 | 5 | Instruction Following | `internal/health/checker.go` defines exported type `Checker` and exported function `NewChecker(cfg config.HealthCheckConfig) *Checker`. |
| R47 | 5 | Instruction Following | `internal/health/checker.go` defines method `(*Checker) Run(ctx context.Context, client *http.Client, upstreams []config.UpstreamConfig)`. |
| R48 | 5 | Instruction Following | `internal/health/checker.go` defines method `(*Checker) IsHealthy(upstreamID string) bool`. |
| R49 | 5 | Instruction Following | `internal/server/server.go` defines exported type `Server` and exported function `New(cfg *config.RootConfig) (*Server, error)`. |
| R50 | 5 | Instruction Following | `internal/server/server.go` defines method `(*Server) Start(ctx context.Context) error`. |
| R51 | 5 | Instruction Following | `internal/server/server.go` defines methods `(*Server) ProxyAddr() string` and `(*Server) AdminAddr() string`. |
| R52 | 5 | Instruction Following | `internal/server/server.go` defines method `(*Server) MetricsSnapshot() metrics.Snapshot`. |
| R53 | 5 | Code Correctness | On the admin listener, `GET /admin/v1/metrics` responds with HTTP `200`, `Content-Type: application/json; charset=utf-8`, and a body encoding `metrics.Snapshot` as UTF-8 JSON. |
| R54 | 5 | Code Correctness | On the admin listener, `POST /admin/v1/upstreams/{id}/drain` returns HTTP `202` with an empty body when drain is accepted for a known active upstream, and HTTP `404` with body exactly `unknown upstream` and `Content-Type: text/plain; charset=utf-8` when the id is unknown or already removed, per `prompt7.md`. |
| R55 | 5 | Code Correctness | On the proxy listener, the default route forwards supported methods and paths per `prompt7.md` and returns HTTP `503` with body exactly `no eligible upstream` and `Content-Type: text/plain; charset=utf-8` when no upstream is eligible. |
| R56 | 3 | Code Correctness | For each upstream, outbound proxy URLs use that upstream’s configured absolute `http` or `https` base (scheme, host, optional port) together with the incoming request path and raw query; health checks and circuit probes resolve their configured paths against the same base URL. Caching parsed bases is optional. |

---

## Fulfillment checklist (positive phrasing)

Use the **Fulfilled when** column as the statement to mark **yes** when the implementation meets the rubric. Wording is affirmative and self-contained for scoring or checklists.

| ID | Fulfilled when (mark ✓ / fulfilled) |
|----|--------------------------------------|
| R01 | A non-empty INFO-level plain-text line is logged to stderr **after** both TCP listeners have bound successfully, and the line clearly indicates startup. |
| R02 | Stderr startup output contains **both** the proxy and admin bound addresses as `host:port` substrings (on one line or across lines). |
| R03 | After `config.Load` succeeds, at least one non-empty plain-text INFO line on stderr confirms successful configuration load. |
| R04 | Whenever an upstream leaves the active pool after drain (natural completion or grace with cancel), stderr receives at least one non-empty INFO line that includes that upstream’s **id**. |
| R05 | On each **closed → open** circuit transition, stderr logs an INFO line that includes the upstream **id** and shows the breaker is **open**. |
| R06 | On each **open → closed** circuit transition, stderr logs an INFO line that includes the upstream **id** and shows the breaker is **closed**. |
| R07 | Metrics snapshot data is updated and read under synchronization so `MetricsSnapshot()` and HTTP metrics never show torn or half-updated fields (mutex, RWMutex, or equivalent). |
| R08 | No lock that protects upstream pool or metrics aggregation remains held across blocking upstream HTTP (`Do` / `RoundTrip`, header wait, body read). |
| R09 | Successful proxy attempts record duration from just before outbound send until response headers are available to the proxy. |
| R10 | Failed proxy attempts (no response headers) record duration from just before outbound send until the failure completes without headers. |
| R11 | `transport_error` is recorded **true** exactly when no upstream response headers arrived; otherwise **false**. |
| R12 | Whenever response headers exist, the observation includes the correct upstream HTTP status code. |
| R13 | Canceling `Start`’s context triggers graceful `http.Server.Shutdown` on the **proxy** server (not raw `Close` only). |
| R14 | Canceling `Start`’s context triggers graceful `http.Server.Shutdown` on the **admin** server (not raw `Close` only). |
| R15 | Each `Shutdown` uses a **5-second** grace window (e.g. `context.WithTimeout` with `5 * time.Second`). |
| R16 | Health polling stops issuing **new** checks once `Start`’s context is canceled. |
| R17 | Health-check goroutines return and end their loops promptly after context cancel (no hang). |
| R18 | Circuit recovery stops issuing **new** probes once `Start`’s context is canceled. |
| R19 | Recovery-probe goroutines return and end their loops promptly after context cancel (no hang). |
| R20 | `SIGINT` and `SIGTERM` cancel the same context passed into `Server.Start`, beginning shutdown. |
| R21 | Bad or missing `-config` yields non-empty stderr and exit code **1**. |
| R22 | Unreadable config file yields non-empty stderr and exit code **1**. |
| R23 | `config.Load` validation failure yields non-empty stderr and exit code **1**. |
| R24 | Failure to bind proxy **or** admin listener yields non-empty stderr and exit code **1**. |
| R25 | Signal-driven shutdown ends the process with exit code **0**. |
| R26 | Normal completion of `Start` after signals (nil or benign cancel error) is treated as success—process exits **0**, not **1**. |
| R27 | Drain decisions use only path `id` and server state; the POST body is not required for correctness. |
| R28 | Drain in-flight counters reflect only proxied traffic; health and probes do not change them. |
| R29 | `cmd/adaptivelb/main.go` exists and defines `func main()`. |
| R30 | `RootConfig` is exported with the seven specified JSON field names. |
| R31 | `UpstreamConfig` is exported with `id` and `target_base_url` JSON tags on the right fields. |
| R32 | `HealthCheckConfig` is exported with all seven specified JSON tags. |
| R33 | `CircuitBreakerConfig` is exported with all seven specified JSON tags. |
| R34 | `Load(path string) (*RootConfig, error)` is exported from `internal/config`. |
| R35 | `Snapshot` is exported with the five specified JSON tags. |
| R36 | `UpstreamMetrics` is exported with all eleven specified JSON tags. |
| R37 | `Engine` and `NewEngine(windowMax int) *Engine` are exported from `internal/balancer`. |
| R38 | `(*Engine) RecordSuccessfulLatency(...)` is exported with the specified signature. |
| R39 | `(*Engine) ComputeP99Millis(...)` is exported with the specified signature. |
| R40 | `(*Engine) SelectUpstream(...)` is exported with the specified signature. |
| R41 | `State`, `StateClosed` (`closed`), and `StateOpen` (`open`) are exported as specified. |
| R42 | `Manager` and `NewManager(cfg config.CircuitBreakerConfig) *Manager` are exported. |
| R43 | `(*Manager) ObserveProxyResult(...)` is exported with the specified signature. |
| R44 | `(*Manager) State(upstreamID string) State` is exported. |
| R45 | `(*Manager) RunRecoveryLoops(...)` is exported with the specified signature. |
| R46 | `Checker` and `NewChecker(cfg config.HealthCheckConfig) *Checker` are exported. |
| R47 | `(*Checker) Run(...)` is exported with the specified signature. |
| R48 | `(*Checker) IsHealthy(upstreamID string) bool` is exported. |
| R49 | `Server` and `New(cfg *config.RootConfig) (*Server, error)` are exported. |
| R50 | `(*Server) Start(ctx context.Context) error` is exported. |
| R51 | `(*Server) ProxyAddr() string` and `(*Server) AdminAddr() string` are exported. |
| R52 | `(*Server) MetricsSnapshot() metrics.Snapshot` is exported. |
| R53 | `GET /admin/v1/metrics` returns **200**, `application/json; charset=utf-8`, and valid `Snapshot` JSON. |
| R54 | `POST .../drain` returns **202** empty body when accepted, and **404** with body `unknown upstream` and plain-text UTF-8 content type when not. |
| R55 | Proxy forwards per spec and returns **503** / `no eligible upstream` / `text/plain; charset=utf-8` when nothing is eligible. |
| R56 | Proxy, health, and probe URLs are built from each upstream’s configured scheme, host, port, and the correct path (and proxy preserves raw query). |

---

## Notes for auditors

- **R01 vs R02:** Score independently—timing/post-bind (R01) vs presence of both addresses in stderr (R02).
- **R05 vs R06:** One row per transition direction; verify edge-triggered logs, not per-request spam.
- **R09 vs R10:** Success-path timing vs transport-failure-path timing.
- **R11 vs R12:** Boolean semantics vs status capture when headers exist.
- **R13–R15:** Proxy `Shutdown`, admin `Shutdown`, and the shared 5-second shutdown grace behavior.
- **R16–R19:** Health vs probes; scheduling stop vs goroutine exit.
- **R21–R24:** Each startup failure mode separately.
- **R25–R26:** Signal exit `0` vs treating normal `Start` return as success.
- **R29–R52:** Compile-time / symbol and tag checks.
- **R53–R55:** Black-box or integration checks on the bound admin and proxy addresses.
- **R56:** Trace URL construction in proxy, `health.Checker`, and `circuit.Manager` probes.

---

_Total criteria: **56**._
