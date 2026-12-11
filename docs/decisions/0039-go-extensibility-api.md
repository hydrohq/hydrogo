# ADR 0039: Public Go Extensibility API (`github.com/hydrohq/hydrogo`)

- Status: Accepted
- Date: 2026-12-11
- Related: Issue #40

## Context

HydroGo ships a single prebuilt binary (`hydro`) with zero-config SQLite, PostgreSQL RLS, Admin Studio, REST/SSE, and MCP. Teams migrating from code-first frameworks (such as Laravel Go or PocketBase) also need a way to attach **synchronous** business logic (invite-only registration, custom validation/enrichment before record writes, authenticated custom HTTP routes, and scheduled jobs) without maintaining a fork or running a separate sidecar process.

At the same time, HydroGo's composition root (`cmd/hydro`, `package main`) must remain untouched for private overlays (`hydrohq/cloud`, `hydrohq/modules`) and standalone payment addons, and `internal/*` packages must never import `modules/*` (`tools/moduleguard`).

## Decision

1. **Root `package hydrogo` SDK (`github.com/hydrohq/hydrogo`):**
   - Expose a clean, `internal/`-free public Go API (`App`, `DefaultApp`, `Register`, `RegisterPlugin`, `HTTPError`, `Route`, `Cron`, `WorkflowAction`, `Runtime`, `RecordStore`, and lifecycle hooks for member registration, collection records, and paid orders).
   - Standard deployments keep using the prebuilt `hydro` binary with zero Go code. Custom deployments import `github.com/hydrohq/hydrogo` in an `init()` plugin module and compile one binary via `hydro build --with <module-or-dir>`.

2. **Fail-Closed Error Boundary (`api.PublicStatusError`):**
   - Only explicit `hydrogo.HTTPError` values (clamped to `400..499`) surface client-facing status codes, messages, and field maps through HydroGo's `{code, message, fields, request_id}` envelope. Ordinary `error` values returned from hooks remain sanitized behind generic responses.
   - `After*` hooks run post-commit with panic recovery so faulty side-effects never crash HTTP handlers or leak partial state.

3. **Distributed Cron Slot Coordination:**
   - Registered `app.Cron` jobs reuse `internal/cron` and claim an atomic per-minute slot (`ext_cron`) in `internal/jobs/sqlstore` (`TryClaimCronSlot`) so multi-instance deployments run each minute's job at most once.

## Consequences

- External Go modules can extend HydroGo safely while importing only `github.com/hydrohq/hydrogo`, verified in CI via `examples/custom-backend` and `hydro build` tests.
- `cmd/hydro` overlays (`hydrohq/cloud`, `hydrohq/modules`) require zero changes.
- Phase 2 (Durable Workflows, `v0.10.0`) can plug straight into `app.WorkflowAction` / `WorkflowActionByName` and `Runtime`.
