# Architecture Diagrams

Visual companions to [CODEMAP.md](CODEMAP.md), [MASTER_BRIEF.md](MASTER_BRIEF.md), and the decision records under [`docs/decisions/`](../decisions/README.md). Each diagram mirrors the actual package boundaries enforced by `tools/moduleguard` and the runtime wiring in `cmd/hydro`.

## 1. HTTP Request & Security Boundary Lifecycle

Every incoming HTTP request passes through trust-boundary extraction, rate limiting, tenant resolution, and authentication before touching SQL (with fail-closed PostgreSQL RLS when tenancy is enabled).

```mermaid
flowchart LR
  Client["Client / Storefront / Admin SPA"] --> Server["internal/server"]
  Server --> IP["requestmeta.IPExtractor"]
  IP --> RL["security.RateLimiter"]
  RL --> Tenant["internal/tenant Resolver"]
  Tenant --> Auth["internal/auth (Session / API Key / OAuth / Mobile)"]
  Auth --> RBAC["RBAC & Access Rules"]
  RBAC --> Router["internal/router Handlers"]
  Router --> DB["internal/database (SQLite / Postgres RLS / MySQL)"]
  Router --> Cache["internal/cache (In-Memory / Redis)"]
  Router --> Outbox["internal/outbox/sqlstore"]
  Router --> RT["internal/realtime (SSE / WebSocket)"]
```

## 2. Commerce Checkout, Stock Hold & Payment Reconciliation

Stock is reserved before payment redirect. Both asynchronous provider callbacks and the active pending-payment poller converge through the shared settlement path to prevent lost orders and drift (ADR 0013, 0018).

```mermaid
sequenceDiagram
  actor Buyer
  participant API as "modules/commerce/transport"
  participant Svc as "modules/commerce"
  participant DB as "SQL Store (Stock & Orders)"
  participant PSP as "PaymentProvider (add-on)"
  participant Post as "Post-Payment (Ledger / Invoice / Notify)"

  Buyer->>API: POST cart & checkout
  API->>Svc: Create reservation hold & order
  Svc->>DB: Atomic stock hold + pending order
  Svc-->>Buyer: Redirect / payment token
  par Async Callback
    PSP->>API: Signed payment callback
    API->>Svc: Verify signature & apply settlement
  and Pending Reconciliation Poller
    Svc->>PSP: Query status for expired/unpaid holds
    PSP-->>Svc: Paid / failed / pending
    Svc->>Svc: Apply same idempotent settlement path
  end
  Svc->>DB: Mark paid & commit stock
  Svc->>Post: Double-entry ledger + e-invoice + Telegram/Slack/Email
```

## 3. Durable Workflows, Outbox, Webhooks & Realtime Pipeline

State mutations enqueue durable events inside the database transaction. Background workers in `cmd/hydro/serve_workers.go` drain them reliably with retries, SSRF-safe webhook delivery, and tenant-scoped realtime fan-out.

```mermaid
flowchart TD
  Mut["Collection / Commerce / Content Mutation"] --> Tx["SQL Transaction"]
  Tx --> Outbox[("outbox_events table")]
  Outbox --> WF["internal/workflows Engine"]
  Outbox --> WH["internal/webhooks (HMAC + SSRF Guard)"]
  Outbox --> Notif["internal/notify/OutboxWorker (Telegram / Slack / Discord)"]
  Outbox --> Mail["internal/mailer/sqlstore Queue"]
  Mut --> RT["internal/realtime Broker"]
  RT --> SSE["SSE & WebSocket Clients"]
  WF --> Jobs[("jobs table (leases & dead_lettered)")]
  Jobs --> Ops["internal/ops Alarm Watcher"]
  Ops --> Alert["Operational Notifier (deduped critical & recovery)"]
```

## 4. Open-Core & Add-On Overlay Architecture

`core` (`github.com/hydrohq/hydrogo`) owns the CMS, dynamic collections, auth, RLS, admin SPA, and extension contracts. Commercial regional integrations and hosted SaaS orchestration live in separate private repositories applied via overlays.

```mermaid
flowchart TB
  subgraph Core["hydrohq/hydrogo (core)"]
    SDK["Root Go SDK (hydrogo) + extension/v1"]
    CoreInt["internal/* (auth, database, collections, workflows, ops, telemetry)"]
    CoreMod["modules/* (pages, news, site, seo, members, commerce, ledger)"]
    Admin["admin/ (Svelte 5 SPA embedded via internal/adminui)"]
    Cmd["cmd/hydro (single binary)"]
    Cmd --> CoreInt
    Cmd --> CoreMod
    Cmd --> Admin
    Cmd --> SDK
  end

  subgraph Regional["Optional Add-On Modules (overlay)"]
    Pay["PaymentProvider add-ons"]
    Ship["ShippingProvider add-ons"]
    Inv["Invoicing add-ons"]
    GW["Update & Telemetry Gateway (CF Worker + R2 + D1)"]
  end

  subgraph Cloud["Optional Hosted-Platform Overlay"]
    Orch["Multi-tenant Orchestrator / Billing / DNS / Console"]
  end

  Regional -->|apply.sh| Core
  Cloud -->|apply.sh| Core
  Cmd -.->|HTTPS signed updates & Telemetry v2| GW
```

## 5. Signed Auto-Update & Privacy-Safe Telemetry v2 Flow

`hydro serve` checks Ed25519-signed release manifests and sends at most one anonymous heartbeat every 24 hours (opt-out via `HYDRO_TELEMETRY=0`, `DO_NOT_TRACK=1`, or Admin → System → Updates). Source `dev` builds, CI environments, CGI calls, and temporary data directories are skipped automatically (ADR 0038, 0042).

```mermaid
flowchart LR
  subgraph Instance["hydro serve (released binary)"]
    Tel["internal/telemetry (45s delay, 24h tick, env=prod|local)"]
    Upd["internal/updater (Ed25519 verify + atomic swap + rollback)"]
  end

  subgraph Edge["updates.hydrogo.dev (Cloudflare Worker)"]
    RL["60s IP-Hash Rate Limit (IP never stored)"]
    Allow["Strict Allowlist & Edge Country/Continent"]
    Auth["Bearer Token (+ optional domain/IP pin)"]
    Dash["GET /telemetry/dashboard (noindex, strict CSP)"]
    Stats["GET /telemetry/stats?scope=... (HYDRO_ADMIN_TOKEN)"]
  end

  subgraph Store["Cloudflare Storage"]
    D1[("D1: installs + daily_pings")]
    R2[("R2: signed manifests + binaries")]
  end

  Tel -->|POST /telemetry/ping| RL
  Tel -->|DELETE /telemetry/ping (erasure)| RL
  RL --> Allow --> D1
  Upd -->|GET /modules/*| Auth --> R2
  Operator["Maintainer Browser"] --> Dash
  Dash -->|Bearer token in sessionStorage| Stats --> D1
```
