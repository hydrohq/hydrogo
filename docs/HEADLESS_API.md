# HydroGo v2 Headless API Guide

HydroGo is a single-binary headless CMS. It exposes all content, media, taxonomy, and administrative operations over a unified REST API conforming to the envelope specification in `internal/api`.

## 1. Response Envelope

All JSON endpoints respond with standard envelopes:

### Success Envelope
```json
{
  "data": { ... },
  "metadata": {
    "total": 42,
    "offset": 0,
    "limit": 20,
    "has_more": true
  }
}
```

### Error Envelope
```json
{
  "code": "VALIDATION_FAILED",
  "message": "Title is required and must not be empty",
  "request_id": "req_01j7...",
  "fields": {
    "title": "required"
  }
}
```

## 2. Authentication & Credentials

HydroGo supports these authentication methods:

1. **Same-Origin SPA Sessions:**
   - Cookie: `hydro_session` (HTTP-only, Secure, SameSite)
   - CSRF Header: `X-CSRF-Token` (retrieved via `GET /csrf-token`)
   - `POST /api/v1/admin/setup` also requires the CSRF header after fetching `GET /csrf-token`.

2. **Personal Access, Staff Mobile & Member Mobile Bearer Tokens:**
   - Header: `Authorization: Bearer <token>`
   - Staff personal tokens: `POST /api/v1/admin/account/tokens` (`GET` lists, `DELETE /api/v1/admin/account/tokens/{id}` revokes).
   - Staff mobile auth: `POST /api/v1/mobile/auth/login` and `POST /api/v1/mobile/auth/refresh`; compatibility aliases live under `POST /api/v1/auth/mobile/login`, `/refresh`, `/logout`. Device sessions: `GET /api/v1/mobile/auth/devices`, `POST /api/v1/mobile/auth/revoke`, `POST /api/v1/mobile/auth/revoke-all`.
   - Consumer/member mobile auth: `POST /api/v1/mobile/member/auth/login`, `/register`, `/refresh`, `/revoke`, `/revoke-all`; `GET /api/v1/mobile/member/auth/devices`, `GET /api/v1/mobile/member/me`, `GET /api/v1/mobile/member/orders`, `GET /api/v1/mobile/member/orders/{orderID}`, `POST|DELETE /api/v1/mobile/member/push/subscription`. See `api/MOBILE_API_SPECIFICATION.md` and `api/member-mobile-v1.openapi.json`.

3. **API Keys (Headless Frontend / SSR / SSG):**
   - Header: `X-API-Key: <api-key>`
   - Default to read/preview scopes for external static site generators (Next.js, Nuxt, Astro, SvelteKit), and can also carry explicit collection or resource permission scopes when granted.

## 3. Public Read Endpoints

When `public: true` (or `access_rules`) is configured in content types or core modules:

- `GET /api/v1/content/<content-type-id>`: List published items. Supports `?limit=&offset=&after=&sort=&search=&locale=&expand=&filter[field]=value&filter[field][op]=value`, `?mine=1` (signed-in member's own drafts for types with `drafts` + `owner_field`), and exact aggregates with `?aggregate=count,sum:amount&group_by=status&date_trunc=month`. With aggregates, `data` is `{items, aggregates}`.
- `GET /api/v1/content/<content-type-id>/<id>`: Detail of a published item.
- `POST|PUT|DELETE /api/v1/content/<content-type-id>` (and `/{id}`): Public mutations when allowed by the type; batch via `POST /api/v1/content/batch` or `POST /api/v1/content/<type>/batch` with `{"operations":[...]}`. Use `Idempotency-Key` on mutations.
- `GET|POST /api/v1/content/<type>/<id>/attachments` and `GET|DELETE .../attachments/<att_id>`: Private attachment fields for types declaring `kind: attachment` and access rules.
- `GET /api/v1/content/<type>/subscribe`: Server-Sent Events stream (`Last-Event-ID` supported) when the type has `realtime: true`.
- `GET /api/v1/pages`: List published pages (`?locale=en&limit=20`).
- `GET /api/v1/pages/by-slug?locale=en&slug=<slug>` and `GET /api/v1/pages/{locale}/{slug}`: Fetch a published page.
- `GET /api/v1/pages/{id}/preview?token=<token>`: Revision-bound draft preview.
- `GET /api/v1/news?locale=en&limit=20&category=...`: List published news items.
- `GET /api/v1/news/by-slug?locale=en&slug=<slug>` and `GET /api/v1/news/{locale}/{slug}`: Fetch a published article.
- `GET /api/v1/news/{id}/preview?token=<token>`: Revision-bound news preview.
- `GET /api/v1/news/views?slug=...|slugs=a,b` and `POST /api/v1/news/views` (`{"slug":"...","type":"news"}`): Read/increment content view counts (also aliased at `/api/views`).
- `GET /api/v1/search?q=term&collections=a,b&locale=en&limit=&offset=&include_drafts=` : Cross-collection full-text search.
- `GET /api/v1/search/autocomplete?q=te&locale=en`: Public page/news autocomplete suggestions (`{"items":[{title,kind,locale,slug}]}`).
- `GET /media/<id>`: Serve public media assets and image derivatives.

### Realtime & Push

- `GET /api/v1/realtime/events?channels=public:news,staff:commerce`: Authenticated/public SSE stream with `Last-Event-ID` replay.
- `GET /api/v1/realtime/ws?channels=...&last_event_id=...`: WebSocket upgrade for the same channels.
- `GET /api/v1/push/config`: Public push key (`{"public_key":"..."}`).
- `GET|POST /api/v1/push/devices`, `DELETE /api/v1/push/devices/{id}`: Staff push device registry (FCM, APNs token matching `^[A-Za-z0-9._-]{16,512}$`, Web Push).
- `POST|DELETE /api/v1/push/web/subscription` and `POST|DELETE /api/v1/push/mobile/subscription`: Browser/mobile push subscriptions.

## 4. Draft Previews

To preview unpublished drafts or revisions in a decoupled frontend:

1. Editors generate a preview link in Admin: `POST /api/v1/admin/pages/{id}/preview-link` (news: `POST /api/v1/admin/news/{id}/preview-link`).
2. The endpoint returns a revision-bound signed token:
   `GET /api/v1/pages/{id}/preview?token=<signed-token>` (news: `/api/v1/news/{id}/preview`).
3. The preview response is uncached (`Cache-Control: private, no-store`) and stops matching as soon as the draft revision changes.

## 5. Declarative Content Types

To register a new content collection (e.g. Products, Testimonials, Team), add a single YAML file in `content-types/team.yaml`:

```yaml
id: team
label: Team Members
title_field: name
public: true
drafts: true
fields:
  - {id: name, label: Full Name, kind: text, required: true, list: true, searchable: true}
  - {id: role, label: Position, kind: text, list: true, filterable: true}
  - {id: bio, label: Biography, kind: richtext, searchable: true}
  - {id: photo, label: Photo, kind: media}
  - {id: status, label: Status, kind: select, options: [draft, published, archived], list: true, filterable: true}
```

Field flags: `list: true` is an admin list column (scalar fields are not arrays), `searchable: true` powers admin/public `?search=`, and `filterable: true` powers admin/public `?filter[field]=`. Relations use `kind: relation` with `to:` and optional `many: true`; child tables use `kind: lines` with nested `fields`; file fields use `kind: attachment` with `visibility: private`.

Upon server restart (or immediately when applied via MCP `schema_apply`), the collection automatically gets:
- Full Admin CRUD UI at `/admin/content/team`
- Public read API at `/api/v1/content/team` (supports pagination, `?search=`, `?filter[field]=`, `?sort=`, and `?aggregate=`)
- Full revision control and draft workflow.

Admin endpoints include `GET /api/v1/admin/content/{type}/aggregate` for exact aggregates, `POST /api/v1/admin/content/{type}/_import?dry_run=1` for non-mutating CSV/XLSX import validation, `POST .../_import/commit` for idempotent commit, and `GET /api/v1/admin/content/{type}/_template`. The complete machine-readable contract is served at `GET /api/v1/openapi.json`.
