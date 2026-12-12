# HydroGo Reproducible Benchmark Suite

A self-contained, reproducible benchmark runner for measuring HydroGo's release binary footprint, startup latency, memory usage, and concurrent HTTP throughput.

## Quick Start

Run the full suite with a single command from the repository root:

```bash
./benchmarks/run.sh
```

Or invoke the Go runner directly:

```bash
go run ./benchmarks
```

By default, this writes deterministic reports to:
- `benchmarks/results/latest.json`
- `benchmarks/results/latest.md`

## Options

| Flag | Default | Description |
|---|---|---|
| `-duration` | `3s` | Duration of each load workload (`Healthcheck Read`, `Public Content Read`, `Authenticated Content Write`) |
| `-read-concurrency` | `25` | Concurrent workers for read workloads |
| `-write-concurrency` | `25` | Concurrent workers for write workloads |
| `-seed` | `200` | Number of `articles` records seeded before read/write workloads |
| `-json-out` | `benchmarks/results/latest.json` | Output path for the JSON report (empty disables) |
| `-md-out` | `benchmarks/results/latest.md` | Output path for the Markdown report (empty disables) |
| `-postgres-url` | `$HYDRO_BENCH_POSTGRES_URL` | Optional PostgreSQL DSN to benchmark alongside SQLite |

### Benchmarking PostgreSQL (Optional)

SQLite is always benchmarked in an isolated temporary directory. To also benchmark PostgreSQL in the same run, set `HYDRO_BENCH_POSTGRES_URL` (for example against a local container):

```bash
HYDRO_BENCH_POSTGRES_URL="postgres://hydro:hydro@127.0.0.1:5432/hydro_bench?sslmode=disable" ./benchmarks/run.sh
```

## Methodology

1. **Release Binary Build & Size**: Compiles `./cmd/hydro` with `-trimpath -buildvcs=false -ldflags="-s -w -buildid="` into a temporary directory and records the exact byte size and build duration.
2. **Ephemeral Server Isolation**: For each database backend, creates an isolated temporary workspace with a `articles` content-type schema, runs `hydro migrate`, creates a short-lived service-account token, and binds `hydro serve` to an ephemeral `127.0.0.1:<port>`.
3. **Cold Start**: Measures wall-clock time from `hydro serve` process launch until `GET /healthz` returns HTTP `200 OK` (polled every 5 ms).
4. **Memory (Idle & Under-Load RSS)**: Samples process resident set size (via `/proc/<pid>/status` `VmRSS` on Linux, or `ps -o rss=` on other Unix platforms) after startup settling (idle RSS) and continuously every 150 ms during load generation (peak under-load RSS).
5. **Concurrent Workloads**:
   - **Healthcheck Read**: `GET /healthz`
   - **Public Content Read**: `GET /api/v1/content/articles`
   - **Authenticated Content Write**: `POST /api/v1/admin/content/articles` (Bearer service-account token)
   - Computes total requests, error count, requests/sec (RPS), and `p50`, `p95`, and `p99` latencies.

## Unit Tests

```bash
go test -race -count=1 ./benchmarks/...
```
