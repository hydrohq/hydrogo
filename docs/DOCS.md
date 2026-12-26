# HydroGo Documentation

Welcome to the official HydroGo documentation. HydroGo is a high-performance, single-binary headless Content Management System written in Go, powered by an embedded modern admin panel (Svelte 5) and pure JSON REST APIs.

---

## Table of Contents

1. [Overview & Philosophy](#overview--philosophy)
2. [Quick Start](#quick-start)
3. [Architecture & Project Layout](#architecture--project-layout)
4. [Admin Studio](#admin-studio)
5. [Content Types (Declarative YAML)](#content-types-declarative-yaml)
6. [Public REST API Reference](#public-rest-api-reference)
7. [Frontend Integration](#frontend-integration)
8. [Production Deployment](#production-deployment)

---

## Overview & Philosophy

HydroGo is built around a key architectural principle:
- **Headless & Decoupled:** Go serves pure JSON APIs. No HTML/CSS markup is rendered on the server (except transactional emails).
- **Single Binary:** Everything is bundled together into one standalone binary, including database migrations, the Svelte 5 Admin Studio SPA, and the API engine.
- **Multi-Database:** Supports SQLite (zero-config local dev or small sites), PostgreSQL, and MySQL / MariaDB.
- **Extensible via YAML:** Adding new content structures (FAQs, Testimonials, Team Members, Events) requires zero Go or TypeScript code. Just create a YAML schema in `content-types/`.
- **ERP-Lite Operational Primitives & Opt-In Modules:** Add `workflows` (with YAML files in `workflows/` as the single source of truth), `ledger` (double-entry account/journal primitive), `push`, and `commerce` only when your project needs them; country-specific tax, e-invoice, and bank integrations live in external modules.

---

## Quick Start

### Prerequisites
- **Go 1.27+**
- **Node.js 18+** (for frontend development)

### Running Locally with Hot Reload

Start the unified development server:

```bash
go run ./tools/devserver
```

This starts:
- The Go backend at `http://127.0.0.1:8091`
- Admin Studio Vite HMR at `http://127.0.0.1:5173/admin/`
- A reverse development proxy at `http://127.0.0.1:8090/` which proxies all services under a single port!

### First-Run Admin Setup & Live Demo

On an empty SQLite database, `hydro serve` applies migrations automatically and prints a one-time setup link (`http://127.0.0.1:8080/admin/setup?token=...`) to create your first admin account. Want to explore first in your browser? Try the [Live Admin Demo](https://hydrogo.dev/demo/).

---

## Architecture & Project Layout

```
.
├── admin/               # Embedded Svelte 5 + TypeScript + Tailwind Admin Studio SPA
├── cmd/hydro/           # CLI entrypoints (serve, migrate, seed, create-admin)
├── content-types/       # Declarative YAML schemas for custom content types
├── docs/                # Architecture decisions, guides, and API specifications
├── examples/            # Benchmark harness and a side-service example
├── internal/            # Core CMS engine: auth, database, security, media, api
├── migrations/          # Tri-dialect SQL migrations (SQLite, PostgreSQL, MySQL)
├── modules/             # Built-in CMS modules (pages, news, members, site, commerce, seo, analytics)
└── tools/               # Local devserver, code guards, and test runners
```

---

## Admin Studio

Admin Studio is an embedded Single Page Application located under `/admin`.
- **Stack:** Svelte 5 (Runes), TypeScript, Tailwind CSS, shadcn-svelte.
- **Features:**
  - 13-language interface (`en`, `tr`, `de`, `es`, `fr`, `pt`, `it`, `nl`, `ja`, `zh`, `ko`, `ru`, `ar` with automatic RTL)
  - Editable Dashboard Studio, hybrid Workspace Switcher, personal sidebar `Favorites`, and `My Week` personal task hub
  - Spreadsheet-style inline table editing (double-click/`Enter`/`F2`, keyboard grid navigation, sticky first column, persistent drag-resizable columns) and 30-day Collection Trash
  - CRM 4-tab Activity Timeline (`All`/`Notes`/`History`/`Comms` with inbound auto-matching), Calendar Swimlanes, and consistent confirmation dialogs (`tools/confirmguard`)
  - Content editing with rich blocks and markdown
  - Media library with automatic WebP conversion, thumbnail generation, and focal point cropping
  - Member management and authentication logs
  - Granular Role-Based Access Control (RBAC)
  - Dark / Light theme support

---

## Content Types (Declarative YAML)

To create a new content type, simply create a YAML file in `content-types/<id>.yaml`.

### Example: `content-types/faq.yaml`

```yaml
id: faq
label: FAQ
title_field: question
public: true
fields:
  - {id: question, label: Question, kind: text, required: true, list: true, searchable: true, localized: true}
  - {id: answer, label: Answer, kind: richtext, required: true, searchable: true, localized: true}
  - {id: category, label: Category, kind: select, options: [general, billing, technical], list: true, filterable: true}
```

HydroGo automatically creates:
1. Admin Studio CRUD screens under `/admin/content/faq`
2. Public REST API endpoint: `GET /api/v1/content/faq`

Beyond basic fields, YAML schemas support declarative `confirm:` prompts (including typed `require_text` gates), semantic `style`, semantic field `format` (`email`, `phone`, `url` on `text`; `currency` with `currency`/`currency_field`, `percent`, `rating` 0–5 on `number`), multi-language `labels`, field `help`/`placeholder`/`default`, `conversions:` document chains, `views` (`tabs`, `kanban`, `calendar`), and exact-decimal `lines` rollups. See the full guide in [content-types.md](content-types.md).

### CRM/ERP Operations & Admin APIs (`v0.23.0`)

- **Inline Partial Updates:** `PATCH /api/v1/admin/content/{type}/{id}` with `{"fields": {...}, "version": N}` and optional `Idempotency-Key` (enforces optimistic `version` CAS, `read_only_when`, field-level `permission`/`write_permission`, and `Access.Owner` restrictions).
- **Collection Trash (30-Day Soft Delete):** `GET /api/v1/admin/content-trash/{type}`, `POST /api/v1/admin/content-trash/{type}/{trash_id}/restore`, and `DELETE /api/v1/admin/content-trash/{type}/{trash_id}` (confirmed permanent purge). Snapshots preserve encrypted fields at rest and enforce `on_delete: restrict`, `Access.Owner`, `PeriodLock`, and GDPR retention cleanup.
- **Personal Sidebar Favorites:** `GET /api/v1/admin/favorites`, `POST /api/v1/admin/favorites`, and `DELETE /api/v1/admin/favorites/{fav_id}` (pin collections, saved views, and records scoped per `(tenant_id, user_id)`).
- **Inbound Communications Ingest:** `POST /api/v1/admin/comms/inbound` parses RFC 5322 `"Name <email>"` headers, auto-matches records via `format: email`/`phone` (or `id: email`/`phone`) fields, deduplicates by `message_id`, and merges chronologically into the record's unified `Comms` and `All` activity timeline.

---

## Verification, Testing & Quality Gates

HydroGo ships native verification tooling so you can audit schemas, APIs, translations, and UI behavior without external test SaaS:

```bash
# Static + live schema, RBAC, validation, CAS, and state-transition audit
hydro verify --config config.yaml --live --strict

# Generate Playwright API + UI smoke/confirm-gate specs and fail on drift
hydro generate tests --dir content-types --out e2e/generated --ui
hydro generate tests --dir content-types --out e2e/generated --ui --check

# Audit YAML multi-language coverage across configured locales
hydro i18n check --config config.yaml --strict

# Repository CI guards (confirm dialogs on destructive admin mutations, etc.)
go run ./tools/confirmguard
```

The repository also runs a 3,267-case live route security matrix (`TestExhaustiveRouteSecurityAndResilienceMatrix`), concurrency/ledger/sequence/audit-chain invariants (`tests/contract/exhaustive_invariants_test.go`), Go native fuzz targets (`FuzzParseExpr`, `FuzzConfirmPromptYAML`, `FuzzDefinitionYAML`), and a 120-render Playwright UI/RTL audit via `.github/workflows/nightly-qa.yml`.

---

## Public REST API Reference

All successful API responses adhere to the standard envelope:

```json
{
  "data": [...],
  "metadata": {
    "total": 42,
    "limit": 20,
    "offset": 0,
    "has_more": true
  }
}
```

### Endpoints

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/api/v1/pages` | List published pages (`?locale=en`) |
| `GET` | `/api/v1/pages/by-slug` | Fetch page by slug (`?locale=en&slug=about`) |
| `GET` | `/api/v1/news` | List published news articles (`?locale=en&limit=10`) |
| `GET` | `/api/v1/news/by-slug` | Fetch news article by slug (`?locale=en&slug=...`) |
| `GET` | `/api/v1/pages/{locale}/{slug}` | Path form of a published page detail |
| `GET` | `/api/v1/news/{locale}/{slug}` | Path form of a published news detail |
| `GET` | `/api/v1/content/{type}` | Fetch custom content items with `?search=`, `?filter[field]=`, `?aggregate=` and `?group_by=` |
| `GET` | `/api/v1/search` | Cross-collection full-text search (`?q=`) |
| `GET` | `/api/v1/search/autocomplete` | Public page/news autocomplete (`?q=`) |
| `GET` | `/media/{storage_key}` | Public media assets (images, PDFs) |
| `GET` | `/readyz` | Health & readiness probe (`200 OK ready`) |

The opt-in `commerce` module (cart, checkout, orders, payments, shipping)
has its own endpoint/CLI/config reference: [commerce.md](commerce.md).

Serving several customers from one shared database instead of one
deployment per customer is an opt-in, cross-cutting feature covered in
[multi-tenancy.md](multi-tenancy.md).

---

## Frontend Integration

Use [`@hydrohq/client`](../packages/client) (typed, with timeouts and error ids) or plain `fetch`. Public endpoints return `{data, metadata}`:

```typescript
import { createHydroGoClient } from '@hydrohq/client';

const hydro = createHydroGoClient({ origin: 'https://cms.example.com' });
const news = await hydro.listNews('en', 10);          // NewsItem[]
const faq = await hydro.listContent('faq', { limit: 20 }); // any content type
```

Frontend guides (SvelteKit, Next.js, Astro) are on [hydrogo.dev](https://hydrogo.dev); frontend starters are not part of this repository.

---

## Production Deployment

### Building the Binary

```bash
go build -o bin/hydro ./cmd/hydro
```

### Running in Production

```bash
./bin/hydro migrate --config config.yaml
./bin/hydro serve --config config.yaml
```

HydroGo supports both standard HTTP reverse-proxies (Nginx, Caddy, Cloudflare) and FastCGI (`--fastcgi`) environments.

### Without running a server

One Docker image (`deploy/paas/Dockerfile`) runs on Fly.io, Cloudflare Containers, Render and Railway, with SQLite
(persistent volume, or replicated to S3/R2 with Litestream) or PostgreSQL. Config files for each platform live in
`deploy/fly`, `deploy/cloudflare`, `deploy/render` and `deploy/railway`; see
[deployment.md](deployment.md#managed-container-platforms-flyio-cloudflare-containers-render-railway).

More: [getting-started.md](getting-started.md), [deployment.md](deployment.md), [upgrading.md](upgrading.md).


---

## Complete Documentation Index (58 documents)

| Document | Title |
|---|---|
| [docs/DEVELOPMENT.md](DEVELOPMENT.md) | Development |
| [docs/DOCS.md](DOCS.md) | HydroGo Documentation |
| [docs/HEADLESS_API.md](HEADLESS_API.md) | HydroGo v2 Headless API Guide |
| [docs/PROJECT_CONTEXT.md](PROJECT_CONTEXT.md) | HydroGo Project Context |
| [docs/README.md](README.md) | Documentation |
| [docs/SECURITY.md](SECURITY.md) | Security Policy |
| [docs/VISION.md](VISION.md) | HydroGo Architecture & Roadmap (HydroGo 2.0) |
| [docs/admin-customization.md](admin-customization.md) | Customizing the Admin Workspace & App Mode |
| [docs/api/MOBILE_API_SPECIFICATION.md](api/MOBILE_API_SPECIFICATION.md) | Staff Mobile API Specification & Integration Guide |
| [docs/architecture/CODEMAP.md](architecture/CODEMAP.md) | Code map |
| [docs/architecture/CONFIG_PRECEDENCE.md](architecture/CONFIG_PRECEDENCE.md) | Configuration and settings precedence |
| [docs/architecture/MASTER_BRIEF.md](architecture/MASTER_BRIEF.md) | HydroGo Core Master Architecture Brief & Delivery Charter |
| [docs/commerce.md](commerce.md) | Commerce |
| [docs/content-types.md](content-types.md) | Content types |
| [docs/decisions/0001-cms-focus.md](decisions/0001-cms-focus.md) | 0001: Refocus HydroGo as a CMS |
| [docs/decisions/0002-content-types.md](decisions/0002-content-types.md) | 0002: One way to define a content type |
| [docs/decisions/0003-social-sign-in.md](decisions/0003-social-sign-in.md) | 0003: Social sign-in for both admin staff and members |
| [docs/decisions/0004-theme-appearance-css.md](decisions/0004-theme-appearance-css.md) | 0004: Theme contract carries the admin's Appearance CSS |
| [docs/decisions/0005-admin-svelte-spa.md](decisions/0005-admin-svelte-spa.md) | 0005: Headless core, admin panel rebuilt as a Svelte SPA |
| [docs/decisions/0006-freeze-legacy-peripherals-and-view-pipeline.md](decisions/0006-freeze-legacy-peripherals-and-view-pipeline.md) | 0006: Freeze legacy peripherals and native view pipeline |
| [docs/decisions/0007-template-cms-distribution.md](decisions/0007-template-cms-distribution.md) | 0007: Distribute HydroGo as a template CMS |
| [docs/decisions/0008-business-application-capabilities.md](decisions/0008-business-application-capabilities.md) | 0008: Business-application capabilities in core |
| [docs/decisions/0009-core-owned-event-outbox-and-migration-baseline.md](decisions/0009-core-owned-event-outbox-and-migration-baseline.md) | 0009: Core-owned event outbox and a migration baseline for new databases |
| [docs/decisions/0010-generic-reports-and-jobs.md](decisions/0010-generic-reports-and-jobs.md) | 0010: Generic reports and job visibility in core, not per project |
| [docs/decisions/0011-generated-role-permission-tests.md](decisions/0011-generated-role-permission-tests.md) | 0011: Generate per-role permission tests from content types |
| [docs/decisions/0012-commerce-catalog-as-content-types.md](decisions/0012-commerce-catalog-as-content-types.md) | 0012: Commerce catalog as content types, not a new engine feature |
| [docs/decisions/0013-commerce-cart-checkout-module.md](decisions/0013-commerce-cart-checkout-module.md) | 0013: `modules/commerce` for stock, cart, checkout and orders |
| [docs/decisions/0015-commerce-starter.md](decisions/0015-commerce-starter.md) | 0015: `examples/commerce-starter` |
| [docs/decisions/0016-commerce-starter-catalog-sections.md](decisions/0016-commerce-starter-catalog-sections.md) | 0016: Commerce starter catalog sections (category pages, search, galleries) |
| [docs/decisions/0017-commerce-tax-shipping-discounts-currencies.md](decisions/0017-commerce-tax-shipping-discounts-currencies.md) | 0017: Tax, shipping, discount codes and display currencies |
| [docs/decisions/0018-commerce-reconciliation.md](decisions/0018-commerce-reconciliation.md) | 0018: Commerce reconciliation and drift alerting |
| [docs/decisions/0019-commerce-order-notifications-and-member-login.md](decisions/0019-commerce-order-notifications-and-member-login.md) | 0019: Order notifications and storefront member login |
| [docs/decisions/0021-commerce-admin-orders-and-payment-scope.md](decisions/0021-commerce-admin-orders-and-payment-scope.md) | 0021: Admin order screen, order district, and parking payment/carrier verification |
| [docs/decisions/0022-audit-remediation.md](decisions/0022-audit-remediation.md) | 0022: 2026-10-24 audit remediation |
| [docs/decisions/0023-frontend-toolchain-bump-and-sveltekit-3-blocker.md](decisions/0023-frontend-toolchain-bump-and-sveltekit-3-blocker.md) | 0023: Admin toolchain bump; SvelteKit 3 blocked by an env-folding regression |
| [docs/decisions/0024-news-taxonomy-tenant-isolation.md](decisions/0024-news-taxonomy-tenant-isolation.md) | 0024: News taxonomy had no tenant isolation at all |
| [docs/decisions/0025-sveltekit-cve-mitigation-without-the-major-bump.md](decisions/0025-sveltekit-cve-mitigation-without-the-major-bump.md) | 0025: Closing the two SvelteKit CVEs without the blocked version bump |
| [docs/decisions/0026-sveltekit-starter-static-adapter.md](decisions/0026-sveltekit-starter-static-adapter.md) | 0026: `sveltekit-starter` converted to a static SPA (adapter-static) |
| [docs/decisions/0027-realtime-baas-and-row-level-access-rules.md](decisions/0027-realtime-baas-and-row-level-access-rules.md) | 0027: Realtime BaaS (PocketBase Parity) and Row-Level Access Rules |
| [docs/decisions/0028-ai-agent-control-plane-and-mcp.md](decisions/0028-ai-agent-control-plane-and-mcp.md) | 0028: AI-Agent Control Plane & Model Context Protocol (MCP) Architecture |
| [docs/decisions/0029-platform-orchestrator-and-resource-governor.md](decisions/0029-platform-orchestrator-and-resource-governor.md) | 0029: Platform Orchestrator, Resource Governor & Multi-Tenant SaaS Control Plane |
| [docs/decisions/0030-ai-workspace-copilot-and-boutique-factory.md](decisions/0030-ai-workspace-copilot-and-boutique-factory.md) | 0030. Multi-Adapter AI Workspace Copilot and Digital Boutique Factory |
| [docs/decisions/0031-ai-generation-and-prompt-registry.md](decisions/0031-ai-generation-and-prompt-registry.md) | 0031. AI Generation Engine, Prompt Registry, and Section-Based Storefront |
| [docs/decisions/0032-fail-closed-rls-and-zero-dependency-memory-engine.md](decisions/0032-fail-closed-rls-and-zero-dependency-memory-engine.md) | 0032. Fail-Closed PostgreSQL RLS, Zero-Dependency In-Memory Engine, and Storefront Resilience |
| [docs/decisions/0035-framework-like-application-engine-vision.md](decisions/0035-framework-like-application-engine-vision.md) | 0035: Realigning HydroGo as a Framework-like Go CMS & Application Engine |
| [docs/decisions/0036-config-extensions-for-add-on-modules.md](decisions/0036-config-extensions-for-add-on-modules.md) | 0036: Config extensions for add-on modules |
| [docs/decisions/0037-first-run-locale-and-translated-labels.md](decisions/0037-first-run-locale-and-translated-labels.md) | 0037: English first run and translated content type labels |
| [docs/decisions/0038-telemetry-opt-out.md](decisions/0038-telemetry-opt-out.md) | 0038. Installation telemetry is on by default and opt-out |
| [docs/decisions/0039-go-extensibility-api.md](decisions/0039-go-extensibility-api.md) | ADR 0039: Public Go Extensibility API (`github.com/hydrohq/hydrogo`) |
| [docs/decisions/0040-durable-workflows.md](decisions/0040-durable-workflows.md) | ADR 0040: Declarative Durable Workflows |
| [docs/decisions/0041-admin-extension-integrity.md](decisions/0041-admin-extension-integrity.md) | 0041: Optional SHA-256 pinning for Admin extension assets |
| [docs/decisions/README.md](decisions/README.md) | Decision records |
| [docs/deployment.md](deployment.md) | Deployment |
| [docs/getting-started.md](getting-started.md) | Getting started |
| [docs/guides/mcp-agent-guide.md](guides/mcp-agent-guide.md) | HydroGo AI Agent Guide (Model Context Protocol) |
| [docs/multi-tenancy.md](multi-tenancy.md) | Multi-tenancy |
| [docs/telemetry.md](telemetry.md) | Telemetry |
| [docs/upgrading.md](upgrading.md) | Upgrading and versions |
