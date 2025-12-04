# RC7 rubrics — positive fulfillment (brief)

| # | Fulfilled when ✓ |
|---|------------------|
| 1 | Post-bind: stderr INFO logs startup; output contains **both** proxy and admin addresses as `host:port`. |
| 2 | After successful `config.Load`, stderr has a non-empty INFO line indicating config loaded (wording flexible). |
| 3 | On drain removal (natural or after grace cancel), stderr INFO includes that upstream’s **id**. |
| 4 | **Closed→open:** stderr INFO includes id + open. **Open→closed:** stderr INFO includes id + closed. |
| 5 | Metrics snapshot fields updated/read under sync; no torn reads in handlers or `MetricsSnapshot()` (mutex/RWMutex/equivalent OK). |
| 6 | Pool/metrics locks released before blocking upstream I/O (`Do`/`RoundTrip`, headers, body read). |
| 7 | One latency per proxy attempt: from just before outbound send until headers exist or attempt ends with no headers. |
| 8 | `transport_error` true iff no response headers; else false **and** status code stored. |
| 9 | On `Start` ctx cancel: proxy **and** admin servers get `Shutdown` with **5s** grace (e.g. `5 * time.Second`). |
| 10 | Health + recovery goroutines respect `Start` ctx: no new checks/probes after cancel; loops exit (no hang). |
| 11 | `main`: `SIGINT`/`SIGTERM` cancel the ctx passed to `Server.Start`. |
| 12 | Startup fail (bad `-config`, unreadable file, `Load` error, bind fail): non-empty stderr, exit **1**. |
| 13 | Signal-driven graceful shutdown: exit **0** (including benign `Start` / cancel return). |
| 14 | `POST .../drain`: behavior from path `id` + state only; body not required. |
| 15 | Drain in-flight counts **only** proxied assigns/completions; health/probes do not touch it. |
| 16 | Exported API matches Expected Interface (paths, names, signatures, JSON tags, routes). |
| 17 | Proxy/health/probe URLs use each upstream’s configured base + correct path (proxy keeps raw query); parse cache optional. |

_See `rubrics.md` for atomic R01–R56._
