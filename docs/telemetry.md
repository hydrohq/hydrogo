# Telemetry

HydroGo sends one anonymous installation heartbeat per install so the project can
tell how many installs exist, whether they are production or local development,
and which platforms, versions, database dialects and built-in modules are in use.
It is **on by default on first install (opt-out)**, and it never sends content,
customer data, domains, hostnames, IP addresses, custom plugin names or stack
traces.

## What is sent

One `POST` to `https://updates.hydrogo.dev/telemetry/ping`, at most once every 24
hours, the first one about 45 seconds after `hydro serve` starts. The exact body:

```json
{
  "install_id": "30c498e0-5a03-4e0e-9a30-54ea9d077cfb",
  "version": "0.24.0",
  "edition": "core",
  "os": "linux",
  "arch": "arm64",
  "runtime": "standalone",
  "dialect": "postgres",
  "env": "production",
  "tenancy": "single",
  "modules": "auth,commerce,core,media,pages,site",
  "uptime_bucket": "1d-7d",
  "mem_bucket": "128-256MB",
  "req_bucket": "1k-10k",
  "err5xx_bucket": "0"
}
```

| Field | Meaning |
|---|---|
| `install_id` | Random UUID stored in `<data>/.hydro-install-id`. Identifies an installation for de-duplication and erasure requests; it is not derived from hardware, hostname or IP. |
| `version`, `edition` | Release tag and `core` / `modules` build. |
| `os`, `arch`, `runtime` | `runtime.GOOS`/`GOARCH` and `standalone` / `docker` / `cgi`. |
| `dialect` | `sqlite`, `postgres` or `mysql`. |
| `env` | `production` or `local`, inferred locally from non-PII signals (`--dev`, loopback `public_origin` or listen address, runtime mode, OS). Domains and IPs are never transmitted. |
| `tenancy` | `single` or `multi`. |
| `modules` | Sorted, deduplicated allowlist of enabled built-in open-core modules only (`ai`, `analytics`, `auth`, `collections`, `commerce`, `core`, `forms`, `ledger`, `media`, `members`, `news`, `pages`, `push`, `realtime`, `search`, `site`, `workflows`). Custom/private plugin names are stripped. |
| `uptime_bucket` | Coarse uptime range (`<1h`, `1h-24h`, `1d-7d`, `7d-30d`, `>30d`). |
| `mem_bucket`, `req_bucket`, `err5xx_bucket` | Coarse ranges only (e.g. `128-256MB`, `1k-10k`, `0`), never raw numbers. |
| `country`, `continent` | Two-letter country and continent codes added by the Cloudflare edge from the connection; the IP is hashed for rate limiting (60s) and never stored or logged. No city or ASN is stored. |

The receiver (`modules/update-gateway`, Cloudflare Worker + D1) validates every
field against a strict allowlist, rate limits 1 request per 60 seconds per IP hash,
keeps one row per `install_id` (with `first_seen`, `last_seen`, `ping_count`) and
a minimal `daily_pings` row (`day`, `install_id`, `env`, `country`, `version`)
for 30-day active trends.

## Local development vs production & anti-noise

- **First install (released binary):** telemetry starts enabled and sends its
  first heartbeat after ~45 seconds.
- **Local development:** released binaries run with `--dev`, loopback
  `public_origin`/listen address, or desktop OS defaults are still counted so
  trials are visible, but tagged `"env": "local"` so production metrics stay
  clean.
- **Filtered automatically:** nothing is sent from unreleased `dev` builds, CGI
  invocations, known CI environments (`CI`, `GITHUB_ACTIONS`, `GITLAB_CI`,
  `BUILDKITE`, `CIRCLECI`, `JENKINS_URL`, `TF_BUILD`), or ephemeral temporary
  data directories (`/tmp`, `/private/tmp`, `/var/folders`, `os.TempDir()`)
  unless `HYDRO_TELEMETRY=1` is explicitly set.

## Opting out & GDPR / KVKK erasure

Any one of these turns it off; the first two are checked on every start and on
every heartbeat:

```bash
export HYDRO_TELEMETRY=0     # or "false", "off", "no"
export DO_NOT_TRACK=1        # honoured automatically
```

or in the admin: **System → System Updates → Anonymous Product Telemetry →
Disable telemetry**, with an optional **Disable & delete past data** that sends a
`DELETE /telemetry/ping` for your `install_id`. The receiver deletes matching
rows from **both** `installs` and `daily_pings`.

`HYDRO_TELEMETRY=1` forces it on and locks the admin toggle. `HYDRO_TELEMETRY_URL`
replaces the endpoint (useful for self-hosted collectors and tests); an empty
value falls back to the default endpoint.

## Legal & privacy posture (zero PII)

- Designed to stay strictly anonymous (non-personal technical telemetry) under
  GDPR and KVKK: random per-install UUID, coarse buckets only, edge-only country
  and continent codes, zero raw IPs, zero cities/ASNs, zero domains/hostnames,
  zero user/content data, and one-click erasure of all rows for an `install_id`.
- No request paths, page views, admin actions, user emails or record counts.
- No free-form errors or stack traces; only a coarse 5xx count bucket.
- No third-party analytics or ad trackers: the worker writes to a D1 database
  owned by the project.

Decision records: [0038-telemetry-opt-out](decisions/0038-telemetry-opt-out.md),
[0042-telemetry-usage-and-environment](decisions/0042-telemetry-usage-and-environment.md).
