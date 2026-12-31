# 0042. Telemetry environment tagging, built-in module usage, and anti-noise rules

Date: 2026-12-30
Status: Accepted

## Context

[ADR 0038](0038-telemetry-opt-out.md) switched anonymous installation telemetry to
default-on opt-out. Reviewing the first month of `hydro-telemetry` D1 rows showed
63 total IDs: 3 persistent long-running installs and 60 single-ping or
short-lived test/local runs triggered by released binaries during verification
and local development. Without environment separation or anti-noise filtering,
real deployments could not be distinguished from temporary smoke tests, and we
could not tell which built-in modules or tenancy modes were actually used.

## Decision

1. **Tag environment instead of dropping local development.** Released binaries
   in local development still ping (so adoption and local macOS/Windows trials
   are visible), tagged with `"env": "local"` instead of polluting production
   counts. Production instances are tagged `"env": "production"`. Classification
   uses only non-PII signals (`devMode`, whether `http.public_origin` or listen
   address is loopback/local, runtime mode, and OS) — domains and IPs are never
   sent.

2. **Add strictly allowlisted usage metadata.** Add four optional fields to the
   ping payload (all backwards-compatible with older clients):
   - `env`: `production` or `local`
   - `tenancy`: `single` or `multi`
   - `modules`: sorted, deduplicated comma-separated allowlist of built-in
     open-core modules only (`custom`/private addon names are stripped on both
     client and server)
   - `uptime_bucket`: coarse bucket (`<1h`, `1h-24h`, `1d-7d`, `7d-30d`, `>30d`)

   On the receiver (`modules/update-gateway`), also store Cloudflare's
   edge-derived `continent` code (alongside `country`), a `ping_count` counter,
   and a minimal `daily_pings` table (`day`, `install_id`, `env`, `country`,
   `version`) for 30-day active trends. No IPs, cities, ASNs, hostnames,
   domains, or user/content data are ever stored.

3. **Filter ephemeral test noise by default.**
   - Increase `defaultStartDelay` from 15s to 45s so short smoke checks exit
     before pinging.
   - Skip `DefaultEndpoint` when `dataDir` is empty, `.`, or inside a temporary
     directory (`/tmp`, `/private/tmp`, `/var/folders`, `os.TempDir()`) unless
     `HYDRO_TELEMETRY=1` is explicitly set.
   - Expand CI detection to `CI`, `GITHUB_ACTIONS`, `GITLAB_CI`, `BUILDKITE`,
     `CIRCLECI`, `JENKINS_URL`, and `TF_BUILD`.
   - Unreleased `dev` builds and CGI invocations continue to skip telemetry.

4. **Preserve full erasure.** `DELETE /telemetry/ping` removes the caller's
   `install_id` from both `installs` and `daily_pings`.

## Consequences

- First-install telemetry remains on by default (opt-out via `HYDRO_TELEMETRY=0`,
  `DO_NOT_TRACK=1`, or Admin → System → System Updates).
- Operators can inspect exact live payload JSON (including the new fields) in
  Admin → System → System Updates before/after toggling.
- Any future field that could carry user-supplied strings, domains, IPs, or
  content remains prohibited without a new decision record.
