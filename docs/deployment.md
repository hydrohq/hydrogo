# Deployment

HydroGo is one static binary plus a config file and a data directory. Pick one of these.

For commerce, `commerce.max_line_quantity` sets the maximum units of one
product per cart or checkout line (default `100`, valid range `1`–`1000`).

## VPS or any Linux server

1. Install the binary (`install.sh`, see [getting started](getting-started.md)) and create the project on the server with `hydro new`, or copy yours.
2. Set the production values in `config.yaml` (or `HYDRO_*` environment variables):
   `http.public_origin: "https://cms.example.com"`, `security.secure_cookies: true`, `security.enable_hsts: true`. Enroll admins in MFA before using `mfa_required_roles`.
3. Run it under systemd:

```ini
# /etc/systemd/system/hydrogo.service
[Service]
User=hydro
WorkingDirectory=/srv/mysite
ExecStart=/usr/local/bin/hydro serve --config config.yaml
Restart=on-failure
```

4. Put Caddy or nginx in front for TLS: see [`deploy/caddy`](../deploy/caddy) and [`deploy/nginx`](../deploy/nginx). When running behind a reverse proxy or CDN, set `http.behind_proxy: true` and list the proxy ranges in `http.trusted_proxies`. Enable `http.trust_cf_connecting_ip` only when all traffic arrives through Cloudflare and the front proxy (Caddy/nginx) strips or ignores the `CF-Connecting-IP` header from non-Cloudflare sources; otherwise client IPs can be spoofed.

## Docker

`ghcr.io/hydrohq/hydrogo` (linux/amd64 and arm64). Mount a project at `/app` or a config at `/app/config.yaml`, and a volume at `/app/data`. [`deploy/docker-compose.prod.yml`](../deploy/docker-compose.prod.yml) is a full example with Caddy.

Building the image yourself needs BuildKit (`docker buildx`, included in current Docker releases); the classic builder cannot read `--platform=$BUILDPLATFORM` and stops at the first stage. Build from a clean `git clone`: `.dockerignore` keeps `node_modules` and `.svelte-kit` out of the context, but a checkout with its own `admin/node_modules` is the usual cause of a failing `npm run build` stage.

Order matters on a new database: `hydro migrate`, then `hydro create-admin --email ... --password-stdin` (and, for staff who are not administrators, `hydro create-user --email ... --role viewer --permissions a,b --password-stdin`), then `hydro serve`. With Docker that is `docker compose run --rm -T hydrogo migrate --config /app/config.yaml` before `up`. `serve` refuses an unmigrated database and says so.

Set `HYDRO_PUBLIC_ORIGIN` (or `http.public_origin`) to the address people use. HydroGo answers `421` to any other `Host` header, and the message names the host it expects; a service in the same Docker network that calls `http://hydrogo:8080` must send the public host in its `Host` header.

Set `HYDRO_SITE_URL` (or `http.site_url`) to the external frontend/website URL (e.g. `http://localhost:3000` during local development or `https://www.example.com` in production). The admin panel's "Live" link in the top bar uses this target. If omitted, it falls back to `http.public_origin`; if neither is configured, the button is hidden.

## Managed container platforms (Fly.io, Cloudflare Containers, Render, Railway)

For sites where you do not want to run a server: no OS patching, no firewall, no TLS to renew.
All four use one image, [`deploy/paas/Dockerfile`](../deploy/paas/Dockerfile), built from the repository root.
Its [entrypoint](../deploy/paas/entrypoint.sh) fixes volume permissions, generates the production secrets,
restores the database from a replica when the disk is empty, runs `hydro migrate`, creates the first admin on a
fresh database and starts the server. Configuration is environment variables only.

| Platform | Config | Disk | Notes |
|---|---|---|---|
| Fly.io | [`deploy/fly/fly.toml`](../deploy/fly/fly.toml) | volume (persistent) | cheapest always-on option; machine stops when idle |
| Cloudflare Containers | [`deploy/cloudflare/`](../deploy/cloudflare) | ephemeral | Workers Paid plan, beta. Needs Litestream + R2 |
| Render | [`deploy/render/render.yaml`](../deploy/render/render.yaml) | disk (paid instances) | Blueprint, secrets asked in the dashboard |
| Railway | [`deploy/railway/railway.json`](../deploy/railway/railway.json) | volume | add a volume at `/app/data` in the dashboard |

Any other Docker host (Koyeb, Northflank, a VPS with Docker) works with the same image.

### What fits where

- **Content sites** (corporate, blog, news, docs, restaurant): the default. SQLite on a persistent volume, or SQLite
  replicated to S3/R2 with Litestream when the disk is ephemeral. One app per site.
- **Commerce and anything that moves money**: use PostgreSQL. Set `HYDRO_DATABASE_DIALECT=postgres` and
  `HYDRO_DATABASE_DSN` (the entrypoint then skips SQLite and Litestream), and keep media in S3/R2. A volume lives on a
  single host with only periodic snapshots, which is not enough for orders and payments.
- **Many tenants on one deployment**: use `tenancy` with PostgreSQL (see [multi-tenancy](multi-tenancy.md)), not one
  app per customer.
- **Frontend**: HydroGo is headless. Host the storefront or site (SvelteKit, Astro) on Cloudflare Pages or any static/Node
  host and point it at the API origin.

### Environment

| Variable | Purpose |
|---|---|
| `HYDRO_PUBLIC_ORIGIN` | the site's canonical https origin. Falls back to the platform URL on Fly, Render and Railway |
| `HYDRO_ADMIN_EMAIL`, `HYDRO_ADMIN_PASSWORD` | first admin, created only on a fresh SQLite database (or with `HYDRO_BOOTSTRAP_ADMIN=true`, which resets that user's password). Keep the password in the platform's secret store |
| `HYDRO_OAUTH_STATE_KEY` | optional 32+ byte random key for OAuth login state cookies (generated per-process when unset in dev; set in production when OAuth is enabled across restarts) |
| `LITESTREAM_REPLICA_URL` | `s3://bucket/path`. Replicates SQLite every second and restores it on boot. Also `LITESTREAM_ACCESS_KEY_ID`, `LITESTREAM_SECRET_ACCESS_KEY`, `LITESTREAM_ENDPOINT` (R2 or other S3-compatible), `LITESTREAM_REGION` |
| `HYDRO_MEDIA_STORAGE_DRIVER=s3` | Litestream replicates the database only. On an ephemeral disk keep uploads in S3/R2 (`HYDRO_MEDIA_S3_BUCKET`, `_ENDPOINT`, `_REGION`, `_ACCESS_KEY`, `_SECRET_KEY`) |
| `HYDRO_AUTO_MIGRATE` | `true` by default; set `false` to run `hydro migrate` yourself before each rollout |
| `HYDRO_PAAS_TRUSTED_PROXIES` | CIDRs whose `X-Forwarded-For` is believed. Defaults to private address space, which is where platform proxies connect from |

The server answers `421` to any `Host` other than the public origin. Attach a custom domain on the platform, then set
`HYDRO_PUBLIC_ORIGIN` to it; the platform's own hostname stops working. Health checks therefore use a TCP check
(Fly) or the platform's own probe; the image's built-in `HEALTHCHECK` calls `127.0.0.1`, which is exempt.

### Fly.io

```bash
cp deploy/fly/fly.toml fly.toml          # Fly builds from the directory holding fly.toml
fly launch --no-deploy --copy-config --name my-site --region fra
fly secrets set HYDRO_ADMIN_PASSWORD='...' HYDRO_PUBLIC_ORIGIN=https://www.example.com
fly deploy --ha=false                    # exactly one machine: SQLite has a single writer
fly certs add www.example.com            # then a CNAME to my-site.fly.dev
```

The volume is snapshotted daily by Fly; `hydro backup sqlite` and `fly ssh console` cover manual backups. Set a spending
alert in the Fly dashboard: usage above the included credit is billed.

### Cloudflare Containers

Needs the Workers Paid plan; Containers are in beta, so expect changes. The Worker in `deploy/cloudflare/src/index.ts` proxies
every request to one container, passes every `HYDRO_*` and `LITESTREAM_*` variable and secret into it, and probes
`/healthz` before forwarding.

```bash
cd deploy/cloudflare && npm install
npx wrangler r2 bucket create my-site                   # database replica (and media if you use S3 mode)
npx wrangler secret put HYDRO_ADMIN_PASSWORD
npx wrangler secret put LITESTREAM_ACCESS_KEY_ID        # R2 API token, S3-compatible
npx wrangler secret put LITESTREAM_SECRET_ACCESS_KEY
npx wrangler secret put HYDRO_OAUTH_STATE_KEY           # optional, when OAuth is enabled
npx wrangler deploy                                     # edit vars and routes in wrangler.jsonc first
```

The container sleeps after ten idle minutes and the next request waits for a cold start (a few seconds plus the
Litestream restore). One Worker deployment (`name` in `wrangler.jsonc`) per site. The default `lite` instance has 256 MiB:
set `CONTAINER_INSTANCE` to `basic` if the process is killed for memory.

### Render and Railway

Render: New > Blueprint, blueprint path `deploy/render/render.yaml`, fill in the admin password. Railway: create a service
from the repository, set the config file to `deploy/railway/railway.json`, add a volume mounted at `/app/data`, then set
`HYDRO_ADMIN_EMAIL` and `HYDRO_ADMIN_PASSWORD`.

### Verified and not verified

Tested locally: the image, the entrypoint (first boot, restart, production mode, Litestream restore onto a wiped disk) and
the Cloudflare Worker (type check, `wrangler deploy --dry-run` including the image build).

Tested live on **Fly.io**: deploy from a clean checkout, `/healthz` and the admin panel over HTTPS, HSTS, data surviving a
machine restart, an idle machine waking on the first request (about 2 seconds), and a custom domain with
`HYDRO_PUBLIC_ORIGIN` switched to it.

Not tested live: Cloudflare Containers, Render and Railway. Report what you hit.

Point a custom domain at Fly with a **CNAME** to `<app>.fly.dev` rather than A/AAAA records: the IP addresses belong to the
app and change if it is destroyed and recreated.

## Production Secret Validation

Keep any payment gateway's payment time limit below the 30-minute stock
reservation period: otherwise a shopper may pay after the reservation expires,
leaving a payment that cannot safely fulfill the order.

When running in production (`HYDRO_ENV=production`, `APP_ENV=production`, or `GO_ENV=production`), HydroGo enforces strict security validation on startup. The process will refuse to start with an explicit error if any critical secret is empty or set to placeholder values (`CHANGE_ME`):

- `HYDRO_OAUTH_STATE_KEY` (when set): HMAC signing key for OAuth state cookies (at least 32 characters).
- `security.preview_signing_key` (when set): signing key for draft preview tokens (at least 32 characters).
- `analytics.hash_key` (when analytics is enabled): must not use a development/placeholder key.
- Webhook secrets: `secret` fields declared under `webhooks` or `HYDRO_WEBHOOK_SECRET`.
- Secrets of any enabled payment gateway (see the add-on module's documentation).

Sessions and password recovery tokens are opaque random tokens hashed in the database and do not require `HYDRO_JWT_SECRET` or `RECOVER_SECRET`.

In non-production environments (development/testing), HydroGo starts normally while logging actionable warnings.

## Invitations and password resets

An invitation (`POST /api/v1/admin/users/invites`, needs SMTP) and a password reset (`POST /api/v1/admin/users/{id}/password-reset-link`, or the e-mail a person requests) end in a link to the admin panel, `/admin/accept-invite?token=...` and `/admin/reset-password?token=...`. Those pages set the password and send the person to `/admin/login`. Without SMTP, an administrator can still copy the reset link from the Users screen and pass it on, and `hydro create-user` opens accounts directly.

## Shared hosting (CGI/FastCGI)

See [`deploy/hosting/README.md`](../deploy/hosting/README.md). Use PostgreSQL or MySQL once traffic grows beyond a small site.

## Databases and In-Memory Cache

SQLite (default) for small sites; PostgreSQL or MySQL/MariaDB for more traffic or several instances (`database.dialect`, `HYDRO_DATABASE_DSN`).

HydroGo includes a built-in, zero-dependency embedded `MemoryStore` (`internal/cache`) providing thread-safe TTL caching, atomic counters, rate limiting, pub/sub, and worker pools out of the box without requiring external daemons. For clustered deployments running across multiple instances, set `HYDRO_REDIS_URL` to synchronize rate limits and caches across nodes.

## Storefront in front of Hydro (lessons from a real launch)

- **Route every Hydro path to Hydro.** When a separate storefront (SvelteKit, Next...) shares the domain with Hydro and a proxy splits traffic by path, Hydro must also get `/auth/*` (admin sign-in), `/csrf-token`, `/admin*`, `/api/v1/*`, `/media/*`, `/member/*` and `/healthz`. A missing `/auth/*` makes the admin show "Unknown network error" on sign-in because the request lands on the storefront.
- **Server-side calls on loopback need the public Host.** With `http.public_origin` set, Hydro answers only to that host (421 otherwise). A storefront calling `http://127.0.0.1:PORT` sends `Host: 127.0.0.1:PORT` and every page fails with a 5xx. Either call Hydro through a loopback-only proxy site that rewrites `Host` (Caddy: `http://127.0.0.1:8181 { bind 127.0.0.1; reverse_proxy 127.0.0.1:8180 { header_up Host shop.example.com } }`) or use the public URL. Node's `fetch` ignores a `Host` header you set.
- **Do not trust the client IP header blindly.** Only enable `http.trust_cf_connecting_ip` when the origin accepts traffic from Cloudflare only (proxy rejects other sources) and `http.trusted_proxies` lists your proxy.
- **Cache invalidation instead of waiting for a TTL.** Public content reads are not cached by Hydro, but storefronts usually cache them for a few seconds. Subscribe the storefront to the `content.created`, `content.updated` and `content.deleted` webhook topics (`HYDRO_WEBHOOK_URL`, `HYDRO_WEBHOOK_SECRET`, `HYDRO_WEBHOOK_TOPICS=...`) and clear its cache when one arrives, so admin edits show up at once. Keep a short TTL as a fallback.
- **Service accounts** (`hydro service-account create`) use the reserved `@hydrogo.invalid` e-mail domain: the admin keeps them out of the staff list, no person can register such an address, and each run creates a new account, so revoke the ones you no longer need (`hydro service-account revoke --name ...`) or reuse a name.
- **Many ids in a list filter.** `filter[field][in]=` takes at most 50 comma-separated values and 256 bytes in total; split longer id lists into several parallel requests.

## Health and Readiness Probes

HydroGo exposes `/healthz` for load balancers and orchestrators. It actively pings the connected database (`db.PingContext`), returning HTTP 200 `OK` when healthy and HTTP 503 `database unavailable` if the database connection fails.

For reverse proxies like Caddy or Nginx, internal endpoints under `/api/v1/internal/*` (such as the On-Demand TLS `check-domain` route) should be restricted to loopback traffic only. In-memory negative caching protects the database from brute-force domain queries.

## Backups

Backups can run automatically via HydroGo's built-in background scheduler or manually via the CLI:

- **Automated Nightly Backups**: Enable with `HYDRO_BACKUP_ENABLED=true` (or `backup.enabled: true` in `config.yaml`). Configured by default to run at 03:00 local time (`HYDRO_BACKUP_HOUR=3`) saving snapshots to `data/backups/` (`HYDRO_BACKUP_DIR` or `backup.local_dir`), with optional S3/Cloudflare R2 archival (`backup.s3_bucket`).
- **CLI Trigger**: Run `hydro backup auto` to trigger the configured automatic routine immediately, or run manual dialect backups: `hydro backup sqlite --destination backups/ --media-dir data/media` (or `postgres` / `mysql`). Always test `hydro restore` on a scratch copy before you need it.

On PostgreSQL the audit tables use forced row-level security, so the application's own database user cannot dump or restore them. Set `HYDRO_PG_PRIVILEGED_ROLE` to a role that user may `SET ROLE` to: for backups, one with `BYPASSRLS` and `pg_read_all_data`; for `hydro restore postgres` into an empty database, one that can also create objects there. Without it the command stops with a hint instead of writing an incomplete backup.

## Frontend

Deploy your frontend separately and point it at the API. The SvelteKit starter runs as a Node server (`npm run build && npm start`) next to HydroGo.

## Shipping and Carrier Management

HydroGo supports both manual and provider-driven shipping fulfillment:

- **Manual Carrier Selection (`manual`)**: In production deployments where physical branches generate barcodes or shipping labels at dispatch, operators select the manual carrier option and input the tracking number and tracking URL manually either via the embedded admin panel or via `POST /api/v1/admin/commerce/orders/{id}/shipment`.

## Hash-chained audit log

Audit events are already immutable in the database (triggers reject updates
and deletes). For businesses that must show the log was not altered, turn on
the audit chain:

```yaml
audit:
  chain: true          # on by default in projects made with --preset erp-lite
```

Every new audit event then gets a link: its position per tenant and a SHA-256
over the previous link and the event's fields. Writers queue on the tenant's
head row (one extra row lock per audit write: audited writes of a tenant are serialized), so the chain never forks.
Events written before the chain was switched on stay outside it.

```bash
hydro audit verify --config config.yaml    # recomputes every link; exit 1 if anything is off
hydro audit head   --config config.yaml    # JSON: the latest position and hash per tenant
hydro audit relink --config config.yaml   # link events written while audit.chain was off
hydro audit verify --anchor :1520:9f2c…    # TENANT:SEQ:HASH, a head you saved earlier
```

`verify` reports a changed event, a missing event or link, a moved head and
events that were written after the chain began but are not in it. Someone
who can write to the database (and lifts the triggers) could rebuild the
entire chain consistently, so save the output of `hydro audit head` outside
the database now and then (a ticket, a mailbox, WORM storage) and pass it as
`--anchor`: verification then proves that the exact link you saved is still
in the chain. MySQL is covered by statement tests only; PostgreSQL and
SQLite are exercised with concurrent writers.

## Backing up MySQL

`hydro backup mysql --config config.yaml --destination backups/mysql-1 --media-dir data/media` runs the client tools of the same family as the server: MySQL's `mysqldump` and `mysql` for a MySQL server. MariaDB's tools write the values of generated columns, which a MySQL server refuses on restore, so a backup made that way could not be restored; HydroGo stops before writing it and says so. Install the MySQL client, or point `HYDRO_MYSQLDUMP` and `HYDRO_MYSQL` at it. MariaDB tools against a MariaDB server are fine.

Restore into an empty staging directory with the restore controls enabled:

```bash
hydro restore mysql --config config.yaml --snapshot backups/mysql-1 \
  --destination backups/mysql-1.staging \
  --sessions-revoked --egress-quarantined --old-writes-blocked
```

`hydro backup auto` and `hydro backup now` also support `--database-dialect mysql`.

