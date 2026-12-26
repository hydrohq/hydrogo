# HydroGo

**Your whole backend in one Go binary — with a real CMS built in.**

[![Release](https://img.shields.io/github/v/release/hydrohq/hydrogo)](https://github.com/hydrohq/hydrogo/releases/latest)
[![License: PolyForm Shield 1.0.0](https://img.shields.io/badge/License-PolyForm%20Shield%201.0.0-blue.svg)](LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/hydrohq/hydrogo.svg)](https://pkg.go.dev/github.com/hydrohq/hydrogo)
[![Architecture: Single Binary](https://img.shields.io/badge/Architecture-Single%20Binary-darkgreen)](docs/decisions/0005-admin-svelte-spa.md)

Auth, REST API, an admin studio your editors can actually use, PostgreSQL row-level security and a native MCP server, in one executable. Start on SQLite with zero config; move to PostgreSQL without rewriting anything.

| Building a… | Start with | You get |
|---|---|---|
| Content site | `hydro new app --preset blog` | Pages, news, media and an editor your client can use without you |
| SaaS backend | `hydro new app --preset saas` | Members, OAuth sign-in, per-record access rules, typed TypeScript client |
| Internal tool / CRM | `hydro new app --preset crm` | Companies, contacts and deals as YAML schemas, with an audit trail |
| ERP-lite operations | `hydro new app --preset erp-lite` | Exact-decimal line items, approvals, double-entry ledger primitive, print templates |
| Store | `hydro new app --preset commerce` | Catalog, cart, checkout and payments, already running live stores |

[Try Live Admin Demo](https://hydrogo.dev/demo/) &bull; [Watch 18s Product Film](https://hydrogo.dev/video/hydrogo-promo-v023-fast.mp4) &bull; [Try Live API Explorer](https://hydrogo.dev/#api-explorer) &bull; [Documentation](https://hydrogo.dev/docs) &bull; [Coming from PocketBase](https://hydrogo.dev/docs/getting-started/coming-from-pocketbase) &bull; [Architecture Vision](docs/VISION.md)

![HydroGo Admin Studio](https://hydrogo.dev/images/hydro-admin.webp)

| Dashboard Studio (`v0.23.0`) | Spreadsheet CRM/ERP & Favorites |
|---|---|
| ![Dashboard Studio](https://hydrogo.dev/images/studio-dashboard.webp) | ![CRM/ERP Spreadsheet](https://hydrogo.dev/images/studio-crm-spreadsheet.webp) |
| **Visual Workflows & Human Approvals** | **Native MCP Server & AI Access** |
| ![Visual Workflows](https://hydrogo.dev/images/studio-workflows.webp) | ![AI Access & MCP](https://hydrogo.dev/images/studio-mcp-ai.webp) |

---

## 5-Second Quick Start (Zero Config)

Download the binary and run `hydro serve` in an empty folder — no `config.yaml` required:

```bash
curl -fsSL https://github.com/hydrohq/hydrogo/releases/latest/download/install.sh | sh
export PATH="$HOME/.local/bin:$PATH"
hydro serve
```

On first boot, HydroGo creates `./hydro_data/hydro.db` (SQLite WAL), `./hydro_data/media`, and `./content-types`, applies migrations, and prints your one-time browser setup link:

```text
Admin setup: http://127.0.0.1:8080/admin/setup?token=...
API & Docs:  http://127.0.0.1:8080/api/v1/openapi.json
```

Prefer scaffolding a full domain preset up front? Use `hydro new`:

```bash
hydro new mysite --preset saas
cd mysite && hydro serve
```

`hydro serve` auto-loads `config.yaml`, migrates the empty SQLite database in development, and prints the one-time browser setup link (or pass `--admin-email` to `hydro new` to create the admin in the CLI).

Available presets (`hydro new --list-presets`): `minimal`, `blog`, `corporate`, `docs`, `news`, `tr-news`, `saas`, `commerce`, `boutique`, `restaurant`, `crm`, `erp-lite`.

---

## Fluent TypeScript SDK (`@hydrohq/client`)

Install the pre-built `@hydrohq/client` tarball from the latest release (works with npm, pnpm, yarn, and bun):

```bash
npm install https://github.com/hydrohq/hydrogo/releases/latest/download/hydrohq-client.tgz
```

Or generate a standalone typed SDK from your instance with `hydro sdk generate`.

Query any collection with typed filters, relation expansion, keyset cursor pagination, and realtime SSE:

```ts
import { createHydroGoClient } from "@hydrohq/client";

const hydro = createHydroGoClient("http://127.0.0.1:8080");

const { data, metadata } = await hydro
  .collection<Article>("articles")
  .list({
    locale: "en",
    filter: { status: "published" },
    expand: ["author"],
    limit: 20,
  });

const unsub = hydro.collection("articles").subscribe((event) => {
  console.log(event.action, event.record);
});
```

Generate typed schemas directly from your live OpenAPI 3.1 spec:

```bash
hydro sdk generate --content-types-dir content-types --out ./sdk --lang typescript
```

---

## Coming from PocketBase?

| PocketBase | HydroGo | What Changes |
|---|---|---|
| `pb_data/data.db` | `hydro_data/hydro.db` | Same single-binary SQLite WAL simplicity out of the box |
| Collections in the admin UI or migrations | Studio + `content-types/*.yaml` | Edit in the browser or commit plain YAML schemas to git |
| `@request.auth.id` rules | `access_rules` (`public`, `member`, `admin`, `@auth.id`) | Visual preset selector in Studio + expression evaluator |
| `pb.collection(...)` | `@hydrohq/client` `.collection(...)` | Keyset cursor paging, `expand`, `iterate()`, SSE `subscribe()` |
| SQLite only | SQLite WAL, PostgreSQL (forced RLS), MySQL | Graduate to Postgres RLS without rewriting application code |
| `pocketbase update` command | Ed25519 updates + 60s `.prev` rollback | Automatic pre-upgrade snapshot and boot-failure recovery |

---

## Production Highlights

- **13-Language Admin Studio (LTR + RTL):** Built-in UI translations for `en`, `tr`, `de`, `es`, `fr`, `pt`, `it`, `nl`, `ja`, `zh`, `ko`, `ru`, and `ar` (automatic `dir="rtl"`), lazy-loaded per language.
- **HTTP Email (Resend & Postmark) + SMTP:** Send transactional email via HTTPS (`HYDRO_MAIL_PROVIDER=resend|postmark`) on any PaaS or container host, or use SMTP / direct MX.
- **OAuth2 & Generic OIDC in 2 Minutes:** Google, GitHub, Apple, Discord, Microsoft, plus any OIDC provider via `HYDRO_OAUTH_OIDC_ISSUER_URL` (`/.well-known/openid-configuration`), toggled live in **Site → Auth & OAuth2**.
- **Operational Alerts & Outbox Webhooks:** Fan out order and drift alerts to Slack, Discord, and Telegram, and connect n8n / Zapier / Make via HMAC-SHA256 webhooks.
- **Community MIT & Ecosystem Packs:** Add [`hydro-stripe`](https://github.com/hydrohq/hydro-stripe) (Checkout, Subscriptions, Portal), [`hydro-paddle`](https://github.com/hydrohq/hydro-paddle) (Paddle Billing v2 MoR), [`hydro-meilisearch`](https://github.com/hydrohq/hydro-meilisearch), or commercial **Regional Pack: Turkey** (`hydro-modules`). Enterprise Suite connectors (SAML 2.0, SCIM 2.0, SIEM, Shippo, Stripe Tax, Xero, Twilio) are in **Early Access / Commercial Roadmap** on top of core compile-time add-on hooks — see [hydrogo.dev/integrations](https://hydrogo.dev/integrations).
- **Scope & Architecture Boundaries:** Core provides **ERP-lite operational primitives** (master-detail exact-decimal lines, human-in-the-loop approvals, immutable cancel/amend, opt-in double-entry ledger primitive), not monolithic country-specific tax, e-invoice, or bank suites (which live in external modules). Declarative YAML files in `workflows/` remain the single source of truth for automation (Visual Workflow Studio edits/visualizes over that model), while `workflows`, `ledger`, `push`, and `commerce` stay opt-in until enabled in `config.yaml`.
- **Declarative CRM & ERP-Lite Workflows (`v0.19`–`v0.21`):** Document conversion chains (`conversions:`), record notes/`@mentions`/unified comms timeline, transactional bulk edit & atomic record merge, Trial Balance & AR/AP Aging reports, plus declarative YAML `confirm:` (with typed `require_text` gates), semantic `style`, multi-language `labels`, and field `help`/`placeholder`/`default`.
- **Spreadsheet CRM/ERP UX, Semantic Fields, Trash & Favorites (`v0.23`):** Semantic `format` (`email`, `phone`, `url`, `currency`, `percent`, `rating`) with `currency`/`currency_field`, `PATCH /api/v1/admin/content/{type}/{id}` inline table editing (double-click/`Enter`/`F2`, keyboard navigation, sticky first column, drag-resizable columns), 30-day collection soft-delete Trash (`/api/v1/admin/content-trash/{type}`), personal sidebar `Favorites` (`/api/v1/admin/favorites`), and inbound comms ingest (`POST /api/v1/admin/comms/inbound`) merged into the unified record timeline.
- **Built-In Verification & Automated Testing (`v0.22`):** Zero-external-tool verification with `hydro verify --live --strict` (static PII/confirm/state/i18n + live RBAC/validation/CAS/transition checks), `hydro generate tests --ui --check` (Playwright API + UI specs with drift detection), `hydro i18n check`, `tools/confirmguard`, a 3,267-case live route security matrix, concurrency invariants, Go native fuzzing, and nightly 120-render UI/RTL audits.
- **Standalone Auto-TLS (`--ssl=auto`):** Run `hydro serve --config config.yaml --ssl=auto --domain cms.example.com` for automatic Let's Encrypt HTTPS, HSTS, and secure cookies without a reverse proxy.
- **Native MCP Server:** Built-in `stdio` (`hydro mcp --config config.yaml`) and HTTP (`/api/v1/mcp`) JSON-RPC server exposing 8 tools: `list_content_types` (`schema_list`), `define_content_type` (`schema_apply`), `query_collection` (`content_query`), `mutate_record` (`content_mutate`), `system_info`, `system_verify_audit`, `workflow_list`, and `workflow_runs` (the last two when workflows are enabled).
- **Tamper-Evident Audit & Forced RLS:** Fail-closed `app.tenant_id` PostgreSQL Row-Level Security and SHA-256 hash-chained audit logs (`hydro audit verify`).
- **S3 / R2 Media & Scheduled Backups:** Local disk or S3-compatible object storage with automatic WebP processing and signed snapshots.

```json
// .cursor/mcp.json
{
  "mcpServers": {
    "hydrogo": {
      "command": "hydro",
      "args": ["mcp", "--config", "/path/to/config.yaml"]
    }
  }
}
```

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

### Resource use

| Measure | Value |
|---|---|
| Binary size (release flags, `CGO_ENABLED=0`) | 62.6 MB (linux/arm64), 63.8 MB (macOS arm64) |
| Time from start to `/healthz` ready | about 90 ms (macOS, empty database, migrations applied) |
| Memory at idle (RSS) | about 105 MB (Linux container with `standard`; macOS measured 104 to 105 MB for both `compact` and `standard`) |
| Memory under load (RSS) | 95 to 107 MB in the 1 CPU container; up to about 190 MB natively with 30 to 50 concurrent clients |

Run `go run ./tools/bench` to measure your own machine, or point it at a running server with `-target`, `-token` and `-host`.

---

## Repository Structure

| Directory | Purpose |
|---|---|
| `cmd/hydro/` | CLI commands (`serve`, `new`, `doctor`, `verify`, `generate`, `i18n`, `mcp`, `migrate`, `backup`, `sdk`, `service-account`) |
| `admin/` | Svelte 5 + TypeScript + Tailwind embedded admin panel SPA |
| `internal/` | Engine core: database abstraction, collections, cache, security, MCP, media, auth |
| `modules/` | Domain modules: `pages`, `news`, `members`, `site`, `seo`, `commerce` |
| `content-types/` | Stock and user declarative YAML content definitions |
| `migrations/` | Dialect-complete SQL migrations (SQLite, PostgreSQL, MySQL) |
| `packages/client/` | `@hydrohq/client` typed TypeScript API client |
| `examples/` | Backend examples: `side-service` (daemon integration), `benchmark` (load schemas) |
| `tools/` | Development harness: `devserver`, `check` (CI runner), `confirmguard`, `codeguard`, `bench` (load testing) |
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
- **Telemetry:** On by default, one anonymous heartbeat per install at most once a day (first one after the first minute of `hydro serve`). Sends only installation counts — `install_id` (random UUID), version, edition, OS/arch, runtime, DB dialect, coarse RAM/traffic/5xx buckets, and an edge-derived 2-letter country code; never IPs, domains, content, or PII. See the exact live payload in Admin **System → System Updates**, opt out with one click (optionally deleting the past record) or `HYDRO_TELEMETRY=0` / `DO_NOT_TRACK=1`. Details: [docs/telemetry.md](docs/telemetry.md).
- **License:** [PolyForm Shield License 1.0.0](LICENSE). The source is public and this is a source-available license, not an OSI-approved open-source one. Free to use, modify, and self-host for your own personal, agency, client, and SaaS app backends. You may not offer HydroGo as a competing managed CMS product or hosted CMS service.
