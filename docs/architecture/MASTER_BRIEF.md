# HydroGo Core Master Architecture Brief & Delivery Charter

- **Repository:** `github.com/hydrohq/hydrogo`
- **Public Roadmap & Delivery Board:** `https://github.com/orgs/hydrohq/projects/1` (`HydroGo Core Roadmap & Delivery`)
- **Status:** Active Charter (`HG-01`)

---

## 1. Purpose & Core Architecture Constitution

HydroGo is a **single-binary Go + embedded Svelte 5** application engine designed to power CMS, CRM, ERP, operational portals, and hybrid workloads from a low-footprint runtime (`~30–60 MB` RAM) with zero server-side Node.js or PHP runtime dependencies.

### Non-Negotiable Boundary Rules (Keeping Core Clean)

| Criterion | Belongs in Core (`hydrohq/hydrogo`) | Stays Outside Core (External Go Modules / App Packs) |
|---|---|---|
| **Domain Independence** | Generic primitives reused across `>= 60%` of business apps (exact decimal math, state machines, durable workflows, Master-Detail lines, calendar/Kanban views, generic `aggregate`, `html/template` print). | Vertical-specific business logic, industry terminology, custom pricing engines, settlement rules, or regional carrier/payment/consent SDKs. |
| **Schema & Data Model** | Declarative `content-types/*.yaml`, expression-indexed `collections`, `relations`, 3-dialect DB support (`SQLite`, `PostgreSQL FORCE RLS`, `MySQL`), and `App.RegisterMigration` (`ext_<namespace>_`). | Customer-specific YAML schemas, seed packs, and vertical relational migrations. |
| **Extensibility** | Public Go SDK (`hydrogo.App`), `hydro build --with ...`, sandboxed `admin/extensions` (`/admin/ext/{extID}/`), `AdminSidebarProvider`, `NotificationProvider`, `AIProvider`. | Direct forks or vertical `if/else` patches inside Core packages. |
| **Binary Footprint** | Embedded static Svelte 5 Admin SPA (`go:embed`), `@media print` HTML document rendering. | **Never embed Headless Chromium** (`~300 MB` bloat + sandbox surface); heavy batch PDF rendering uses an optional external sidecar bridge. |

### The 80/20 Rule (Avoiding the "YAML Turing-Complete Trap")
- **80% Declarative (`content-types` YAML + generic Admin primitives):** CRUD, Master-Detail line items, Kanban/Calendar views, saved filter tabs, generic `aggregate` KPIs, `@media print` templates, and standard workflow triggers.
- **20% Real Code (Go SDK + Svelte Extensions):** Complex scheduling heuristics, double-entry accounting/ledger SQL tables (`App.RegisterMigration`), reconciliation, and custom operational views stay in clean Go and Svelte modules rather than inventing a programming language inside YAML.

---

## 2. Verified Core Baseline (`v0.14.1` + PR `#72`)

- **Runtime & Storage:** Single binary embedding Svelte 5 (`internal/adminui`), supporting `SQLite`, `PostgreSQL` (`NOSUPERUSER NOBYPASSRLS` + `FORCE ROW LEVEL SECURITY`), and `MySQL`, with automatic 3-dialect expression indexes (`internal/collections/sqlstore/indexes.go`).
- **Declarative Schemas & Workflows:** `content-types/*.yaml`, exact `decimals`, server-side `computed` fields, gapless `sequence` numbering, `rules` (`assert` / `readonly`), RBAC-guarded `states.transitions`, durable `workflows/` engine with declarative `when` conditions and `Runtime.TriggerWorkflow`, webhooks, cron, FTS + Meilisearch (`search`), auth-aware SSE/WS (`realtime`), Redis Pub/Sub, hash-chained `audit_events`, and `hydrotest`.
- **Admin App Shell (PR `#72`):** `admin_theme` presets (`default`, `soft-app`, `minimal-rail`, `force_light`, same-origin `/admin/custom.css`), role-scoped `admin_app` (`app_mode`, `default_route`, `sidebar_config`, `show_collections`), Go/Svelte `admin/extensions` (`/admin/ext/{extID}/`), and live `AdminSidebarProvider` (`/api/v1/admin/sidebar-data` + `staff:sidebar` SSE + `sidebar-bottom`/`header-right` widgets).
- **Client SDK Distribution:** `@hydrohq/client` and generated TypeScript clients are distributed exclusively via `hydro sdk generate` and signed GitHub Release tarballs (`https://github.com/hydrohq/hydrogo/releases/latest/download/hydrohq-client.tgz`), **never published to npm**.
- **Existing Subsystem Skeletons to Evolve (Not Rewrite):** `internal/updater/`, `internal/media/`, `internal/ai/` (`openai_compat.go`), `internal/notify/` (`outbox.go`), `internal/erasure/`, `internal/xlsx`, and `internal/jobs`.

---

## 3. Locked Technical Invariants & Engineering Guardrails

Any PR touching these subsystems must satisfy these invariants directly:

1. **Master-Detail Exact Decimal Invariant (`float64` Forbidden):**
   - All child `line_total` calculations and parent `rollup: sum(...)` aggregations MUST use Core's exact decimal arithmetic engine (`half away from zero`). Floating-point arithmetic on money or line quantities is forbidden.
2. **Calendar Conflict & Full Save-Pipeline Invariant (`mode: calendar`):**
   - Drag/drop, resize, and quick-create mutations MUST execute the full record create/update pipeline so YAML `rules` and Go `BeforeRecordCreate` / `BeforeRecordUpdate` conflict hooks run every time, backed by `expectedVersion` CAS, DB resource-interval locking, and `idempotency_key`. Conflicts revert cleanly in the UI and display a structured error with `request_id`.
3. **Atomic Delta Stock & Audit Ledger (`modules/commerce`):**
   - Interactive restocks and adjustments default to atomic `+N / -N` delta operations (`available = available + $delta WHERE available + $delta >= 0`) inside a single SQL transaction enforced by `UNIQUE(tenant_id, idempotency_key)`.
   - Physical inventory overrides (`SetStock`) accept `expected_available` CAS (returning `409 Conflict` on concurrent orders) and record a reconciliation movement row (`kind: "count"`, `delta = available_after - available_before`) so the ledger never loses audit continuity.
4. **Updater Safety & `.prev` Split-Brain Prevention (`internal/updater/`):**
   - **Release Tracks (`alpha | beta | stable`):** Default installations track `stable` only and ignore `-alpha` / `-beta` GitHub prereleases. Opt-in `alpha` and `beta` tracks allow soak testing before `stable` promotion.
   - **`CustomBuild` Overwrite Lock:** `hydro build` stamps `customBuild=true`, `builtPlugins`, and `builtGoVersion` via `-ldflags`. `updater.Apply` locks stock binary replacement when `CustomBuild == true` and surfaces the exact `hydro build --core vX.Y.Z` CLI upgrade command in Admin System UI.
   - **Split-Brain & Precondition Gates:** Startup enforces a fail-closed `schema_version` compatibility gate (an older `.prev` binary refuses to boot against a newer DB schema), migrations follow `v0.14.x+` expand-and-contract discipline (with `MinUpgradeFrom` gating older versions), and `hydro-update.json` supports `min_go_version`, `upgrade_steps[]`, `breaking_changes[]`, `config.yaml` preflight validation, and automated pre-migration snapshots.
5. **Plugin SQL Isolation & Shared Transaction (`App.RegisterMigration`):**
   - External modules needing relational ledgers or strict FK joins use `App.RegisterMigration(namespace, steps)` across SQLite, PostgreSQL, and MySQL.
   - The migration runner **fail-closed** enforces the `ext_<namespace>_` table prefix and PostgreSQL `FORCE ROW LEVEL SECURITY` policies, and shares SQL `tx` boundaries (Unit-of-Work) with `collections` writes.
   - Critical, locked, or state-transitioning records must require valid `expectedVersion` optimistic locking rather than silently skipping `0`.
6. **Hybrid Data Architecture Balance (`~90% / ~10%`):**
   - Standard business entities (`~90%`) live in zero-migration YAML `collections` (`data_json` + 3-dialect expression indexes + Master-Detail). High-volume transactional ledgers, inventory reservations, and multi-table financial joins (`~10%`) use isolated SQL tables via `App.RegisterMigration`.

---

## 4. Security & Threat Model

- **Zero Server-Side JS RCE Surface:** Svelte 5 compiles to static assets embedded via `go:embed`. No Node.js or JavaScript VM runs on the HydroGo server for Admin UI rendering.
- **Client-Side XSS Defense in Depth:** Svelte escapes interpolations by default, `tools/codeguard` forbids raw HTML string literals in Go API code, `internal/security/headers.go` enforces strict CSP (`script-src 'self'`, `object-src 'none'`, `frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`), and `/admin/ext/{extID}/` only serves operator-compiled `embed.FS` assets. Remaining `{@html}` sites must use an allowlisted DOMPurify sanitizer (`HG-37`).
- **Single-Binary Atomic Patching:** Updating any embedded frontend dependency rebuilds one Ed25519-signed `hydro` binary in CI; instances patch server and Admin SPA atomically with zero client-side `npm install`.

---

## 5. Delivery Discipline, Backlog Pool & Tiered CI

All planned work (`HG-01`–`HG-44`, plus `#44`, `#46`, and delivered reference PRs `#64`–`#72`) is tracked publicly on **`HydroGo Core Roadmap & Delivery`** (`https://github.com/orgs/hydrohq/projects/1`):

1. **Ready (`v0.15.0-alpha` -> `v0.15.0-beta` -> `v0.15.0`):** Tight vertical slices closing live operational & upgrade risks first:
   - **Pkg 0 (`HG-01`–`HG-02`):** Master Brief + Project Board & Tiered CI.
   - **Pkg 1 (`HG-03`–`HG-05`):** Atomic Stock Delta (`+N/-N`), idempotent movement ledger, CAS physical count & `StockView.svelte` UI (`v0.15.0-alpha.1`).
   - **Pkg 2 (`HG-06`–`HG-08`):** `alpha/beta/stable` release channels, `CustomBuild` lock & `.prev` split-brain `schema_version` / snapshot safety.
   - **Pkg 3 (`HG-09`–`HG-11`):** `App.RegisterMigration` + shared `tx`, record-scoped `private attachment` (`kind: attachment`), mandatory `expectedVersion`.
   - **Docs (`HG-31`):** `hydrogo.dev` docs & changelog sync for PR `#72` and `v0.15.0`.
2. **Triage (`v0.16.0` Demand-Driven Pool):** Operational ERP/CRM primitives (`HG-12`–`HG-18`), Analytics/Print/Excel/Notify/SDK/`workspaces[]`/Config Precedence/XSS hardening (`HG-19`–`HG-23`, `HG-25`, `HG-36`–`HG-37`), Visual Page & Block Editor (`#44`, `#46`), and Launch/Sandbox/Starters (`HG-32`–`HG-35`). Pulled into `Ready` one vertical slice at a time (`WIP=1`) as concrete deployment needs arise.
3. **Deferred (On-Demand Enterprise & Ecosystem Pool):** Visible on the board (`HG-26`–`HG-30`, `HG-38`–`HG-44`: outbound `egress` firewall, `residency:`, external App Packs & `hydro dev`, field AES-256-GCM encryption + domain-separated blind index, `external_refs` / federation, air-gapped mirror, on-prem `AIProvider`, `search_synonyms`, retention/PII masking, Staff SSO, B2B `org_id`, Region Cells / JSON-to-SQL promotion). Held out of implementation until funded/real deployment demand triggers them.
4. **Tiered CI Quality Gates:**
   - **Every PR:** Fast gate — SQLite unit/contract suites, `go test -race -shuffle=on`, `go run ./tools/check` (`codeguard <= 800` lines, `moduleguard`, `migrationguard`, `gosec`, `codegraph -check`), Vitest component checks.
   - **Nightly & Release:** Full 3-dialect live DB matrix (`SQLite` + `PostgreSQL FORCE RLS` + `MySQL`), risk-coverage floor checks (`scripts/risk-coverage.sh`), container builds (`amd64`/`arm64`), and full Playwright browser E2E.
