# Telemetry

HydroGo sends one anonymous installation heartbeat per install so the project can
tell how many installs exist and which platforms, versions and database dialects
are actually in use. It is **on by default and opt-out**, and it never sends
content, customer data, domains, hostnames, IP addresses or stack traces.

## What is sent

One `POST` to `https://updates.hydrogo.dev/telemetry/ping`, at most once every 24
hours, the first one about 15 seconds after `hydro serve` starts. The exact
body:

```json
{
  "install_id": "30c498e0-5a03-4e0e-9a30-54ea9d077cfb",
  "version": "0.7.9",
  "edition": "core",
  "os": "linux",
  "arch": "arm64",
  "runtime": "standalone",
  "dialect": "postgres",
  "mem_bucket": "128-256MB",
  "req_bucket": "1k-10k",
  "err5xx_bucket": "0"
}
```

| Field | Meaning |
|---|---|
| `install_id` | Random UUID stored in `<data>/.hydro-install-id`. Identifies an installation for de-duplication and for the delete request; it is not derived from hardware, hostname or IP. |
| `version`, `edition` | Release tag and `core` / `modules` build. |
| `os`, `arch`, `runtime` | `runtime.GOOS`/`GOARCH` and `standalone` / `docker` / `cgi`. |
| `dialect` | `sqlite`, `postgres` or `mysql`. |
| `mem_bucket`, `req_bucket`, `err5xx_bucket` | Coarse ranges only (e.g. `128-256MB`, `1k-10k`, `0`), never raw numbers. |
| country code | Two letters added by the Cloudflare edge from the connection; the IP is hashed for rate limiting and never stored. |

The receiver (`modules/update-gateway`, Cloudflare Worker + D1) validates every
field against an allowlist, rate limits 1 request per 60 seconds per IP hash, and
keeps one row per `install_id` with `first_seen` / `last_seen`.

## Opting out

Any one of these turns it off; the first two are checked on every start and on
every heartbeat:

```bash
export HYDRO_TELEMETRY=0     # or "false", "off", "no"
export DO_NOT_TRACK=1        # honoured automatically
```

or in the admin: **System → System Updates → Anonymous Product Telemetry →
Disable telemetry**, with an optional **Disable & delete past data** that sends a
`DELETE /telemetry/ping` for your `install_id` and forgets the preference.

`HYDRO_TELEMETRY=1` forces it on and locks the admin toggle. `HYDRO_TELEMETRY_URL`
replaces the endpoint (useful for self-hosted collectors and tests); an empty
value falls back to the default endpoint.

## What it is not

- No request paths, page views, admin actions, user emails or record counts.
- No free-form errors or stack traces; only a coarse 5xx count bucket.
- Nothing is sent when `hydro` runs as a CLI (`new`, `migrate`, `backup`, ...),
  from an unreleased `dev` build, or inside a CI job (`CI` set); only a
  long-running released `hydro serve` pings.
- No third-party analytics: the worker writes to a D1 table owned by the project.

Decision record: [0038-telemetry-opt-out](decisions/0038-telemetry-opt-out.md).
