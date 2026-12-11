# ADR 0040: Declarative Durable Workflows

- Status: Accepted
- Date: 2026-12-11
- Related: Issue #39, ADR 0039

## Context

Synchronously executed HTTP request hooks (`ADR 0039`) handle validation and fast mutations, but backend workflows frequently need **asynchronous, durable execution** across server restarts, delays (`5m`, `24h`), transient downstream HTTP retries, and manual operator replay from the failed step without duplicating earlier side effects.

Existing background mechanisms (`internal/jobs`, `internal/outbox`, `webhooks`) handle single-hop queues and webhook fan-out, but lack multi-step state persistence, delay suspension, template variable chaining between steps, and an operator inspector/replay UI.

## Decision

1. **Opt-In `workflows` Module:**
   - Workflows are strictly gated on `"workflows"` in `cfg.Modules`. When disabled, migrations for `workflow_runs` and `workflow_steps` do not run, no HTTP routes (`/api/v1/admin/workflows*`) are registered, no background worker or cron trigger starts, no MCP workflow tools are advertised, and the Admin sidebar hides Workflows.
   - YAML definitions live under `workflows_dir` (default `workflows/`, overridable via `HYDRO_WORKFLOWS_DIR`).

2. **Multi-Dialect Durable Storage + Fail-Closed PostgreSQL RLS:**
   - Migration `202612110001_workflows` (`module: "workflows"`) creates `workflow_runs` and `workflow_steps` for SQLite, PostgreSQL, and MySQL.
   - Both tables are enrolled in `internal/tenant/BackfillTables` and the PostgreSQL RLS contract suite (`hydrogo_tenant_isolation` with `FORCE ROW LEVEL SECURITY` and fail-closed `current_setting('hydrogo.tenant_id', true)`).
   - Fixed-width 9-digit UTC RFC3339 timestamps preserve exact lexicographical ordering in SQLite due-run queries; MySQL omits `WHERE` on unique indexes so `trigger_event_id` is stored as `NULL` when empty to permit unlimited manual runs while enforcing per-event idempotency.

3. **Crash-Recoverable Execution Engine & Built-in Actions:**
   - `internal/workflows.Engine` claims due runs atomically with lease tokens (`LeaseOwner`, `LeaseToken`, `LeaseUntil`), executes steps sequentially with panic recovery, checkpoints state after every step/delay/retry, and backs off retries exponentially (`Backoff * 2^(attempt-1)`).
   - Built-in actions stay sandboxed without arbitrary code execution or Turing-complete YAML loops: `delay`, `http.request` / `http.post` / `http.get` (routed through `security.NewSSRFProtectedTransport` by default), `mail.send`, `record.create` / `record.update`, and `go.handler` (delegating to `hydrogo.App.WorkflowActionByName` registered in Go via ADR 0039).
   - Event triggers (`member.registered`, `content.created/updated/deleted`, `order.paid`), distributed cron triggers (`internal/cron` + `jobs/sqlstore.TryClaimCronSlot`), Admin HTTP API + Svelte 5 inspector/replay view (`/admin/workflows`), CLI (`hydro workflow validate|list|runs`), and MCP read tools (`workflow_list`, `workflow_runs`) share the same store and engine.

## Consequences

- Teams can author declarative YAML workflows that safely combine delays, SSRF-protected outbound webhooks, emails, collection writes, and strongly typed Go actions without maintaining external queue infrastructure.
- `internal/workflows` imports zero `modules/*` packages (`tools/moduleguard` enforced); service adapters are wired cleanly in `cmd/hydro`.
- Every step boundary checkpoints state in SQL so crashes, restarts, or failed replays resume idempotently without repeating completed earlier steps.
