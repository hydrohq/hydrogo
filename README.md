# HydroGo

**Single-binary headless CMS and application engine written in Go.**

[![Release](https://img.shields.io/github/v/release/hydrohq/hydrogo)](https://github.com/hydrohq/hydrogo/releases/latest)
[![License: PolyForm Shield 1.0.0](https://img.shields.io/badge/License-PolyForm%20Shield%201.0.0-blue.svg)](LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/hydrohq/hydrogo.svg)](https://pkg.go.dev/github.com/hydrohq/hydrogo)
[![Architecture: Single Binary](https://img.shields.io/badge/Architecture-Single%20Binary-darkgreen)](docs/decisions/0005-admin-svelte-spa.md)

HydroGo is a self-contained, high-performance headless CMS and application engine. It combines declarative YAML content modeling, real-time Server-Sent Events (SSE), an embedded Svelte 5 admin panel, and an AI-native Model Context Protocol (MCP) server into one single executable.

Run it on SQLite with zero external dependencies, or connect to PostgreSQL or MySQL for distributed workloads.

[Documentation](https://hydrogo.dev/docs) &bull; [Getting Started](docs/getting-started.md) &bull; [Architecture Vision](docs/VISION.md)

---

## How People Use HydroGo

1. **Single-Binary Headless CMS (`hydro new`):**
   Scaffold a domain preset (`saas`, `blog`, `commerce`, `crm`, `corporate`, etc.), run `hydro serve`, and manage content at `/admin` while your frontend consumes `/api/v1` and `/api/v1/openapi.json` with zero rebuilds on publish.
2. **AI-Assisted Development (`hydro mcp`):**
   Connect Cursor, Windsurf, or Claude Desktop via `hydro mcp --config config.yaml`. AI agents inspect schemas (`schema_get`), create or update `content-types/*.yaml`, manage records, and verify audit logs.
3. **Start on SQLite, Scale to PostgreSQL or MySQL:**
   Begin with embedded SQLite WAL for zero-dependency local development, then switch to PostgreSQL (with opt-in Row-Level Security for multi-tenant isolation) or MySQL in `config.yaml` without changing application code.

---

## Architectural Highlights

```
+-------------------------------------------------------------------------+
|                           HydroGo Single Binary                         |
|                                                                         |
|  +--------------------+  +--------------------+  +-------------------+  |
|  | Embedded Admin SPA |  | REST & Realtime    |  | Native MCP Server |  |
|  | Svelte 5 + Tailwind|  | JSON API + SSE Bus |  | AI Tooling Engine |  |
|  +---------+----------+  +---------+----------+  +---------+---------+  |
|            |                       |                       |            |
|  +---------v-----------------------v-----------------------v---------+  |
|  |               Core Engine, Cache & Collection Bus                 |  |
|  |   Singleflight Dedup | ETag Caching | Rate Limiter | Pub/Sub     |  |
|  +---------------------------------+---------------------------------+  |
|                                    |                                    |
|  +---------------------------------v---------------------------------+  |
|  |                 Pluggable Storage Layer                           |  |
|  |   SQLite (WAL + 0-copy) | PostgreSQL (RLS) | MySQL / MariaDB      |  |
|  +-------------------------------------------------------------------+  |
+-------------------------------------------------------------------------+
```

- **Single Binary Simplicity:** Backend services and the modern Svelte 5 admin interface are compiled directly into a single binary via Go `embed.FS`. No Node.js runtime or NPM dependencies required in production.
- **Declarative YAML Content Modeling:** Define schemas in `content-types/*.yaml`. HydroGo automatically generates typed admin screens, REST CRUD endpoints, search filters, and real-time subscription streams.
- **Model Context Protocol (MCP) Built-In:** First-class native MCP server (`hydro mcp`) allows AI agents (Cursor, Windsurf, Claude Desktop) to inspect schemas, query content, execute workflows, and verify cryptographic audit trails.
- **Self-Healing Diagnostics (`hydro doctor`):** Automated health checks verify database schema integrity, SQLite WAL pragmas, content-type schemas, media permissions, and port availability with optional automatic repairs (`--fix`).
- **High-Performance Read/Write Pipeline:** Zero-copy database row scanning, `singleflight` query deduplication, conditional `ETag` / `304 Not Modified` caching, and optimized SQLite pragmas. See [Performance Benchmarks](#performance-benchmarks) for measured throughput and memory.
- **Zero Build on Publish:** Content edits and publications take effect immediately in the database and API. No static site generator rebuilds or deployment delays.
- **Multi-Tenant Agency Isolation:** Opt-in multi-tenancy with fail-closed PostgreSQL Row-Level Security (RLS) and tenant-scoped connection pools.
- **Unslop Design Standard:** Admin UI crafted with Quiet Chrome, Zinc tokens, strict 4px layout grids, and zero visual noise.

---

## Performance Benchmarks

Measured with `go run ./tools/bench` on one machine (Apple M4, 10 cores, 16 GB), SQLite in WAL mode, `profile: standard`. The tool first publishes 1,000 articles, so a read returns a real page (25 items, about 20 KB). Each scenario runs 10 seconds; the figures are the median of three runs on a fresh database, and the runs differed by under 8%. Every run had 0 errors.

| Setup | Scenario | Clients | Throughput | p50 | p95 | p99 |
|---|---|---|---|---|---|---|
| All 10 cores, native | Public content reads | 30 | **5,080 req/s** | 5.3 ms | 11.8 ms | 15.6 ms |
| | Record writes (authenticated) | 50 | **1,830 writes/s** | 24.3 ms | 55.9 ms | 74.8 ms |
| One thread (`GOMAXPROCS=1`) | Public content reads | 30 | **2,480 req/s** | 5.0 ms | 6.7 ms | 415 ms |
| | Record writes (authenticated) | 50 | **1,810 writes/s** | 2.6 ms | 5.0 ms | 1.3 s |
| Linux arm64 container, 1 CPU, 512 MB | Public content reads | 30 | **1,815 req/s** | 10.1 ms | 53.2 ms | 62.5 ms |
| | Record writes (authenticated) | 50 | **1,320 writes/s** | 34.7 ms | 71.0 ms | 91.5 ms |

The container row is the closest to a small VPS: Docker Desktop on the same Mac, with the load generator on the host going through Docker's port forwarding, so it understates what a Linux host does. The single-thread row shares that thread between server and load generator; its p99 is dominated by pauses under contention, not steady-state latency. Realtime: 20 of 20 SSE streams opened, p95 about 1 ms to establish (the tool measures connection setup, not message fan-out).

### Resource use

| Measure | Value |
|---|---|
| Binary size (release flags, `CGO_ENABLED=0`) | 62.6 MB (linux/arm64), 63.8 MB (macOS arm64) |
| Time from start to `/healthz` ready | about 90 ms (macOS, empty database, migrations applied) |
| Memory at idle (RSS) | about 105 MB (Linux container with `standard`; macOS measured 104 to 105 MB for both `compact` and `standard`) |
| Memory under load (RSS) | 95 to 107 MB in the 1 CPU container; up to about 190 MB natively with 30 to 50 concurrent clients |

CPU use is not reported: the single-CPU rows already show the throughput one core delivers. Your numbers will depend on hardware, content size and disk. Run `go run ./tools/bench` to measure your own machine, or point it at a running server with `-target`, `-token` and `-host`.

---

## Quick Start

### 1. Installation

Download the binary from the [latest release](https://github.com/hydrohq/hydrogo/releases/latest) or install via terminal:

**macOS / Linux:**
```bash
curl -fsSL https://github.com/hydrohq/hydrogo/releases/latest/download/install.sh | sh
```

**Windows (PowerShell):**
```powershell
irm https://github.com/hydrohq/hydrogo/releases/latest/download/install.ps1 | iex
```

**Docker:**
```bash
docker run -p 8080:8080 -e HYDRO_HTTP_ADDRESS=0.0.0.0:8080 -v "$PWD/config.yaml:/app/config.yaml:ro" -v hydro-data:/app/data ghcr.io/hydrohq/hydrogo:latest serve --config /app/config.yaml
```
*(Or download a platform installer - macOS `.pkg`, Windows `Setup.exe`, Linux `.deb`/`.rpm` - from [Releases](https://github.com/hydrohq/hydrogo/releases/latest). See [Getting Started](docs/getting-started.md) for details.)*

**From Source (Go 1.27+):**
```bash
git clone https://github.com/hydrohq/hydrogo.git
cd hydrogo
go build -o bin/hydro ./cmd/hydro
```

### 2. Scaffold a Project

Use `hydro new` (or `hydro init` in an existing directory) to initialize a project with a domain preset:

```bash
hydro new mysite --preset saas --admin-email admin@example.com
cd mysite
```

Available presets (`hydro new --list-presets`):
- `minimal`: Pages, media, and site settings only.
- `blog`: News/blog posts, pages, media, comments, galleries, and FAQ.
- `corporate`: Company site with pages, team, testimonials, and FAQ.
- `docs`: Documentation site with pages, FAQ, and navigation.
- `news` / `tr-news`: High-throughput journalism with homepage sections, masthead, columnists, polls, videos, and ads.
- `saas`: SaaS landing & leads with features, pricing tiers, FAQs, waitlist, and settings.
- `commerce`: Storefront catalog (categories, products, variants) plus cart, checkout, and orders.
- `boutique`: Digital boutique & storefront with catalog, categories, mobile cart, and orders.
- `restaurant`: Restaurant & QR digital menu with categories, items, and reservations.
- `crm`: Customer accounts, contacts, deals, and activities (with audit request-body logging).
- `erp-lite`: Light ERP back office (products, warehouses, accounts, sales orders, invoices, payments, tamper-evident audit chain).

### 3. Verify System Health

Run the diagnostic suite before starting your server:

```bash
hydro doctor --config config.yaml
# Or automatically repair safe local issues (directory permissions, SQLite pragmas):
hydro doctor --config config.yaml --fix
```

### 4. Start the Engine

```bash
hydro serve --config config.yaml
```

- **Admin Panel:** [http://127.0.0.1:8080/admin](http://127.0.0.1:8080/admin)
- **Public REST API:** [http://127.0.0.1:8080/api/v1](http://127.0.0.1:8080/api/v1)
- **OpenAPI Documentation:** [http://127.0.0.1:8080/api/v1/openapi.json](http://127.0.0.1:8080/api/v1/openapi.json)

---

## Declarative Content Modeling

HydroGo replaces manual database migrations for application data with declarative YAML files in `content-types/`:

```yaml
# content-types/features.yaml
id: features
label: Product Features
public: true
drafts: true
revisions: true
realtime: true

fields:
 - {id: name, label: Feature Name, kind: text, required: true, list: true, searchable: true}
 - {id: slug, label: Slug, kind: text, required: true}
 - {id: summary, label: Summary, kind: text, required: true}
 - {id: tier, label: Plan Tier, kind: select, options: [free, pro, enterprise], list: true, filterable: true}
 - {id: description, label: Description, kind: richtext}
 - {id: active, label: Active, kind: boolean, list: true}
```

Saving this file automatically registers:
1. An admin CRUD panel with search, sorting, filtering, and revision history.
2. A typed REST endpoint at `GET /api/v1/content/features` with `?search=`, `?filter[tier]=`, and pagination.
3. A real-time SSE event stream at `GET /api/v1/content/features/subscribe`.

---

## Model Context Protocol (MCP)

HydroGo includes a built-in MCP server for seamless integration with AI coding assistants and autonomous agents:

```bash
# Run standalone MCP stdio server
hydro mcp --config config.yaml
```

### Cursor & Windsurf Configuration

Add HydroGo to your `.cursor/mcp.json` or Claude Desktop configuration:

```json
{
  "mcpServers": {
    "hydrogo": {
      "command": "hydro",
      "args": ["mcp", "--config", "/path/to/hydro.yaml"]
    }
  }
}
```

AI agents can automatically:
- Discover registered content types and schemas (`schema_get`).
- Query, filter, and mutate content records (`content_list`, `content_create`, `content_update`).
- Inspect runtime health and memory metrics (`system_info`).
- Verify cryptographic audit log integrity (`system_verify_audit`).

---

## Repository Structure

| Directory | Purpose |
|---|---|
| `cmd/hydro/` | CLI commands (`serve`, `new`, `doctor`, `mcp`, `migrate`, `backup`, `token`) |
| `admin/` | Svelte 5 + TypeScript + Tailwind embedded admin panel SPA |
| `internal/` | Engine core: database abstraction, collections, cache, security, MCP, media, auth |
| `modules/` | Domain modules: `pages`, `news`, `members`, `site`, `seo`, `commerce` |
| `content-types/` | Stock and user declarative YAML content definitions |
| `migrations/` | Dialect-complete SQL migrations (SQLite, PostgreSQL, MySQL) |
| `packages/client/` | `@hydrogo/client` typed TypeScript API client |
| `examples/` | Backend examples: `side-service` (daemon integration), `benchmark` (load schemas) |
| `tools/` | Development harness: `devserver`, `check` (CI runner), `bench` (load testing) |
| `docs/` | Architecture Decision Records (ADRs), deployment guides, and API documentation |

---

## Contributing

We welcome community contributions! Please review:
1. [CONTRIBUTING.md](CONTRIBUTING.md) for workflow, branch rules, and PR guidelines.
2. [AGENTS.md](AGENTS.md) for architectural invariants (800-line budget, dialect completeness, zero emojis in UI chrome).
3. Run verification before submitting code:
   ```bash
   go run ./tools/check
   ```

---

## Community & License

- **Questions & Showcases:** Share what you are building or ask questions in [GitHub Discussions](https://github.com/hydrohq/hydrogo/discussions), or file bugs via [GitHub Issues](https://github.com/hydrohq/hydrogo/issues) (include `hydro version --json` and `hydro doctor` output for faster triage).
- **Telemetry:** Disabled by default (`pending` until you review the exact JSON payload in Admin **System → System Updates** or set `HYDRO_TELEMETRY=1`). Sends only anonymous installation counts (`install_id`, version, edition, OS/arch, runtime, DB dialect, coarse RAM/traffic/5xx buckets, and edge-derived country code — zero IP, domain, or PII) for product improvement, with one-click past record deletion and `HYDRO_TELEMETRY=0` / `DO_NOT_TRACK=1` opt-out.
- **License:** [PolyForm Shield License 1.0.0](LICENSE). The source is public and this is a source-available license, not an OSI-approved open-source one. Free to use, modify, and self-host for your own applications, websites, stores, and client projects. You may not offer HydroGo as a competing managed CMS product or hosted CMS service.
