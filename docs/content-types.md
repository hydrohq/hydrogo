# Content types

Anything that is not pages, news or members is a content type: one YAML file in `content-types/`. HydroGo derives storage and validation, the admin screens (`/admin/content/<id>`) and, with `public: true`, a read API (`/api/v1/content/<id>`). No Go, no Svelte.

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/hydrohq/hydrogo/main/docs/schemas/content-type.schema.json
id: recipes
label: Recipes
title_field: title
public: true      # serve published records at /api/v1/content/recipes
drafts: true      # records start as drafts; the public API returns only published ones
revisions: true   # keep the last 50 versions, with compare and restore
fields:
  - {id: title, label: Title, kind: text, required: true, list: true, searchable: true}
  - {id: course, label: Course, kind: select, options: [starter, main, dessert], list: true, filterable: true}
  - {id: photo, label: Photo, kind: media}
  - {id: author, label: Author, kind: relation, to: team}
  - {id: method, label: Method, kind: richtext}
```

Field kinds: `text`, `textarea`, `richtext`, `number`, `boolean`, `date`, `datetime`, `select`, `media`, `relation` (`to:` the target type, `many: true` for several). Field flags: `required`, `unique`, `list`, `searchable`, `filterable`, `localized`, `min`, `max`.

**Semantic field formats.** Add `format` to `text` (`email`, `phone`, `url`) or `number` (`currency`, `percent`, `rating` — default bounds `0`–`5`) for server-side validation, OpenAPI format enrichment, CSV/XLSX template examples, `hydro verify --live` negative format probes, and smart table/form rendering (`mailto:`, `tel:`, safe `http(s)` links, copy buttons, star ratings). For `currency`, optionally set a fixed ISO code (`currency: "TRY"`) or reference a sibling field (`currency_field: "currency"`).

**Inline partial updates, Trash, Favorites & Inbound Comms.** Admin tables support spreadsheet-style inline cell editing backed by `PATCH /api/v1/admin/content/{type}/{id}` (`{"fields": {...}, "version": N}`, optimistic `version` CAS, optional `Idempotency-Key`, field-level `permission`/`write_permission`, `read_only_when`, and `Access.Owner`). Deleted collection records move to a 30-day soft-delete Trash (`/api/v1/admin/content-trash/{type}`: `GET`, `POST /{trash_id}/restore`, `DELETE /{trash_id}`) honoring `on_delete: restrict`, `Access.Owner`, `PeriodLock`, and encrypted-at-rest snapshots. Users can pin collections, saved views, and records via `/api/v1/admin/favorites`, and `POST /api/v1/admin/comms/inbound` auto-matches incoming emails/messages against `format: email`/`phone` fields into the unified record timeline.

The complete reference is the header comment of [`internal/contenttypes/definition.go`](../internal/contenttypes/definition.go); the machine-readable form is [`schemas/content-type.schema.json`](schemas/content-type.schema.json) (add the `yaml-language-server` line above for completion and validation in VS Code).

Public API: `GET /api/v1/content/<id>?limit=&offset=&sort=-field&search=&filter[field]=&locale=` and `GET /api/v1/content/<id>/<record-id>`. Responses use the standard `{data, metadata}` envelope. A type holds up to 100,000 records per tenant by default; change it with `limits.records_per_type` in `config.yaml` (a negative value removes the cap). `offset` is limited to 10,000. To walk a long list, pass `metadata.next_cursor` from a page as `?after=` on the next request (no offset; it works with the default order and `sort=created_at`, `-created_at`, `updated_at`, `-updated_at`).

Datetimes are stored as UTC. The admin API presents them the way a `datetime-local` input reads them and accepts them back the same way: `2026-11-02T10:00` (UTC, to the minute), or `2026-11-02T10:00:30` when the value has seconds, so a record read and written back is unchanged. RFC 3339 (`2026-11-02T10:00:00Z`, any offset) is accepted on write, is what the public API returns, and is what hooks receive in `fields`.

Filters work on fields marked `filterable` (text, textarea, select, number, boolean, date, datetime and single relation). `filter[field]=v` is an exact match; `filter[field][op]=v` takes an operator: `ne` (also matches records without a value), `gt`, `gte`, `lt`, `lte` (number and date fields; a date such as `2026-10-01` means midnight UTC), `in` (comma separated, at most 50 values) and `null` (`true` for records without a value, `false` for those with one). On PostgreSQL every `filterable` field is indexed when the server starts (building the first indexes on a large table takes a few seconds), which keeps filtered and cursor-paged lists fast on hundreds of thousands of records. Combine two operators on one field for a range: `filter[amount][gte]=100&filter[amount][lt]=900`. `expand=company,partners` adds the records that those relation fields point to, next to the plain ids, under `expanded` (an object per single relation, an array for `many: true`), so a list can show a company name without one request per row. It works on lists and single records, accepts up to five fields, and on the public API only expands relations to `public: true` types and leaves out related drafts. For a relation field the value is the related record's id, so `filter[company]=<id>` lists the records that belong to one company.

**Sequence numbers.** A text field with `sequence: {prefix: "INV-{yyyy}-", pad: 5}` is numbered by the server: `INV-2026-00001`, `INV-2026-00002`, and so on, without gaps. `{yyyy}`, `{yy}` and `{mm}` in the prefix are the current UTC year and month, and the counter restarts whenever the expanded prefix changes (a new year starts again at 1). The number is taken in the same transaction as the record, so a rejected or rolled-back save does not use one up. It is assigned on create only, never changes, and a value sent by a client is ignored; the field is unique and read-only in the admin. Deleting a record leaves its number unused, as invoicing rules usually require (void instead of delete).

**Money and computed fields.** `decimals: 2` on a number field fixes its decimal places: `12.345` is rejected instead of rounded, and so is a value too large to be held exactly (more than 15 digits including the places). `computed: "quantity * unit_price"` makes the server calculate a number field on every save with exact decimal arithmetic (no floating point), rounding half away from zero to the field's `decimals`. It reads number fields declared before it, so totals can build on subtotals: `subtotal` = `quantity * unit_price`, `tax` = `subtotal * 0.18`, `total` = `subtotal + tax`. Operators are `+ - * /` and parentheses; functions are `abs(x)`, `min(a, b)`, `max(a, b)` and `round(x, places)`. An empty field counts as 0; dividing by zero, or a result that does not fit, rejects the save. The value is stored and returned like any field (so it can be filtered and sorted), a value sent by a client is ignored, and the field is read-only in the admin.

**Rules and states.** Type-level `rules` check and lock records, and `states` turns a select field into a small state machine:

```yaml
rules:
  - assert: "quantity > 0"                  # every saved record must satisfy it
    message: "Quantity must be positive"
  - when: "status == 'posted'"              # a stored record matching `when` is locked:
    readonly: true                          # no edits, no delete
    message: "Posted invoices are locked"
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: approved, permission: invoice.approve}
    - {from: approved, to: posted, when: "total > 0", message: "Nothing to post"}
    - {from: posted, to: void}
```

Conditions use the same expression language as computed fields plus comparisons (`== != < <= > >=`), `&& || !`, `'text'`, `true`, `false` and `empty(field)`, and may only read fields of the type (an unset field equals `""`, `0` and `false`). An `assert` with `when` only applies while `when` holds for the saved record. A failed rule answers 422 with the rule's message (and `fields._rule`). The state field is read-only: new records start in `initial` whatever the client sends, a normal save keeps the stored state, and a change goes through `POST /api/v1/admin/content/<type>/<id>/state` with `{"to": "approved", "version": 3}`. A step that does not exist, or whose `when` fails, answers 422; a step with a `permission` needs a user who holds it (admins hold every permission) and answers 403 otherwise. Readonly rules do not block transitions, so a posted invoice can still be voided, and asserts run on the record as it will be after the change.

**Views: saved tabs and a Kanban board.** `views.tabs` declares the list's saved filters; `views.kanban` turns a select field (or the `states.field`) into a board:

```yaml
views:
  tabs:
    - {id: mine, label: Mine, filter: "owner=@auth.id&status=open", icon: user}
    - {id: today, label: Today, filter: "created_at=@today"}
  kanban:
    id: board
    label: Board
    field: status                     # a select field, or the states.field
    title_field: subject
    card_fields: [owner, due]         # at most 20, each must exist
    columns: [open, doing, done]      # optional, a subset of the field options
```

A tab's `filter` is a list query fragment (as after the `?`): `owner=@auth.id&status=open`, `created_at=@today`, `field=in(a,b)` and `field=from..to` are the accepted shorthands, and `filter[field][op]=` works too. It is validated when the type loads (unknown fields, macros, repeated keys and malformed operators are rejected), and the admin runs it against the list API, so field permissions and filters behave exactly as they do for a hand-typed query. The macros `@auth.id`, `@today`, `@this_week` (Monday..Sunday) and `@this_month` (first..last day) are resolved in UTC when the metadata is served, which returns both `filter` and `resolved_filter` for a signed-in user; an unknown macro fails closed and yields no `resolved_filter`. Tabs and columns whose fields a caller may not read are left out of the schema. A Kanban `field` needs a state machine (`states`) or `require_version: true`: a card move goes through the state endpoint, so a board over a plain select without versioning would have no move and no conflict check. A card is still a record moved with `POST .../{id}/state` (`{"to": <column>, "version": n}`), so the state machine, the step's permission and the version check apply: a stale card answers 409 Conflict, a forbidden step 403. `GET /api/v1/admin/content/<type>/views/counts` returns the badge counts of the saved tabs and the Kanban columns (`{"tabs":[{"id":"mine","count":3}],"kanban":[{"column":"open","count":2}]}`) in one query, under the caller's tenant, owner restriction and field permissions; a tab over a field the caller may not read is omitted rather than counted.

**Batch (admin API).** `POST /api/v1/admin/content/_batch` applies up to 200 `create`, `update` and `delete` operations in one transaction: all of them are saved or none. Body: `{"operations":[{"op":"create","type":"companies","fields":{"name":"Acme"}},{"op":"create","type":"contacts","fields":{"full_name":"Al","company":"$ref:0"}}]}`. `"$ref:N"` stands for the id of the record created by operation N, so related records can be created together. `update` needs `id` and the record's current `version`. On success the response lists `results` (index, type, id, record). On failure nothing is saved and the error names the operation: field errors come back as `operations[1].full_name`. It needs the same write permission as a single save.

Tools: `hydro content-type new <id>` writes a skeleton; `hydro content-type validate` loads every file and reports errors. Restart `hydro serve` after changing a file.

Stock types that ship with the repository (`content-types/`) are copied into your project by `hydro new --preset ...`; delete the ones you do not need.

## Per-type permissions

By default a type is readable with `admin.content.read` and writable with
`admin.content.write`. To restrict one, name its own permissions:

```yaml
permissions: {read: deals.read, write: deals.write}
```

Either side may be left out (that direction keeps the generic permission).
When a side is named, only that permission counts: editors do not get it by
role. Admins hold every permission; for anyone else grant it per user on the
Users screen. Names look like `area.action` and may not start with `admin.`.
Writes cover create, update, delete, state steps and `_batch`; a batch fails
as a whole with 403 if any operation touches a type the caller cannot write.
The `permission` of a state step is added to the same catalog.

## Row access

```yaml
access: {owner: owner, all: deals.read_all}
fields:
  - {id: owner, label: Owner, kind: text, filterable: true}
```

In the admin API, a user without `deals.read_all` only sees records whose
`owner` equals their e-mail address (compared exactly; accounts keep it in
lower case, so write owners in lower case). Lists are filtered in the database (so
paging and totals stay right), reading, editing, deleting, revisions, state
steps and `_batch` on someone else's record answer 404, `expand` leaves out
related records they do not own, and whatever they create or save gets them
as the owner (a value sent for `owner` is replaced). Admins and holders of
the permission see everything. The permission joins the catalog (grant it per
user). The public API (`/api/v1/content/...`) has no users and is not
affected, so a type with `access` cannot be `public`.

## Declarative Row-Level Access Rules (RLS)

Types exposed to public clients or members can declare row-level access rules that govern who can list, read, create, update, or delete records:

```yaml
id: tweets
label: Tweets
title_field: text
public: true
realtime: true
access_rules:
  list: "status == 'published' || @auth.id == record.author_id"
  read: "public"
  create: "@auth.id != '' && @auth.id == record.author_id"
  update: "@auth.id == record.author_id"
  delete: "@auth.id == record.author_id"
fields:
  - {id: text, label: Text, kind: text, required: true}
  - {id: author_id, label: Author, kind: text, required: true}
```

Rules are boolean expressions evaluated against the caller principal and the record fields:
- `@auth.id`: Caller's ID (member ID or admin user ID)
- `@auth.email`: Caller's email
- `@auth.role`: Caller's role (`"admin"`, `"editor"`, `"member"`, etc.)
- `@auth.is_admin`: Boolean flag for platform administrators
- `@auth.is_member`: Boolean flag for logged-in members
- `record.<field>` or `<field>`: Fields of the record (e.g. `record.author_id`, `status`, `created_at`)

Convenience keywords:
- `"public"` or `"true"`: Allowed for everyone (including unauthenticated callers).
- `"admin"`: Allowed only for platform administrators.
- `"member"`: Allowed for any authenticated member.
- `"false"`: Disallowed for all non-admin callers.
- Empty string (`""`): Defaults to allowed for reads on `public: true` types; defaults to denied for mutations (`create`, `update`, `delete`) unless administrator.

Public CRUD Endpoints:
- `GET /api/v1/content/<type>`: Lists records (filtered by `list` rule)
- `GET /api/v1/content/<type>/<id>`: Reads a single record (guarded by `read` rule)
- `POST /api/v1/content/<type>`: Creates a record (guarded by `create` rule)
- `PUT /api/v1/content/<type>/<id>`: Updates a record (guarded by `update` rule)
- `DELETE /api/v1/content/<type>/<id>`: Deletes a record (guarded by `delete` rule)

## Realtime Pub/Sub Subscriptions

Setting `realtime: true` enables Server-Sent Events (SSE) subscriptions for a content type:

```http
GET /api/v1/content/<type>/subscribe
Accept: text/event-stream
```

Whenever a record is created, updated, or deleted, HydroGo broadcasts an SSE event:
```json
event: message
data: {"action":"create","type":"tweets","record":{"id":"rec_1","text":"Hello World","author_id":"usr_1"}}
```

**Row-level event filtering**: Events are filtered per subscriber based on their identity and the type's `read` access rule. If an event contains a record that a subscriber is not permitted to read, HydroGo skips delivering it to that subscriber, preventing unauthorized data leakage in live streams.

## Field permissions

```yaml
- {id: margin, label: Margin, kind: number, decimals: 2, permission: deals.margin}
```

Users without the permission (admins always have it) do not get the field in
admin reads, anything they send for it is ignored and the stored value stays
when they save, and filtering, sorting, grouping or summing by it answers 400.
The field cannot be `required`, `unique`, `searchable`, `localized` or a
sequence, and a type with such fields cannot be `public`. The admin forms
still list the field.

## Aggregation

```
GET /api/v1/admin/content/deals/_aggregate?group_by=stage&sum=amount&filter[owner]=ann@x.test
```

returns `{data: {total: {count, sums}, groups: [{key, count, sums}]}}`.
`group_by` takes a text, select, boolean, date or single relation field,
`sum` up to ten number fields; sums are exact decimals (strings, with the
field's `decimals`). The list filters, `search` and `status` apply, as do row
access and field permissions. The server totals the matching records itself,
so a request that matches more than 20,000 records or forms more than 1,000
groups is answered 422: narrow it with filters.

## CSV export and import

`GET /api/v1/admin/content/<type>/_export` streams the records matching the
list filters as CSV (`id`, then every field the caller may read; lists are
joined with `;`). Cells that start with `=`, `+`, `-`, `@` or a tab are
prefixed with `'` so a spreadsheet does not run them. Row access and field
permissions apply; more than 50,000 matching records end the file with a
`# export incomplete` row (narrow the filters).

`POST .../_import` takes `Content-Type: text/csv`: the first row names fields
(computed, sequence and state fields and `id` are refused), every further row
creates a record. Numbers, booleans (`true/false/1/0/yes/no`) and `;`-separated
relation lists are converted. The whole file is one transaction: the first
bad row answers 422 with `rows[i].<field>` codes and nothing is saved. Add
`?dry_run=1` to validate without saving. Limits: 1,000 rows and 5 MB;
write access, row access and rules apply as for single saves. Create hooks run for every row first (also in a dry run, so a service sees validation-only traffic), before the transaction.

## Service accounts

A side service (accounting, an importer, a nightly job) should not borrow a
person's login. Create it its own identity:

```bash
hydro service-account create --name ledger --permissions invoices.read,invoices.write --expires-days 90 --config config.yaml
```

It prints a bearer token once. The account is a viewer that nobody can sign
in as (random, unseen password) with exactly the permissions you listed on
top; the token expires (default 90 days, at most 365) and is sent as
`Authorization: Bearer <token>` to `/api/v1/admin/...`. Audit entries and
revisions name it `service+ledger@hydrogo.invalid`. Permissions that no
content type declares (type `permissions`, `access.all`, field `permission`,
state-step `permission`) are ignored by the server, so a typo fails closed.
Note that, as a viewer, it can still read types that use the generic content
permissions. Rotate by creating a new account name; end one with
`hydro service-account revoke --name ledger` (tokens revoked, account
disabled). Creating a revoked name again brings it back with the new
permissions and a new token.

## Hooks: ask a side service first

`examples/side-service` is a small standard-library Go service that verifies the
signature and answers hooks and schedules; copy it as the starting point. During development, `hydro dev --service ledger="go run ."` (run it from the project directory) starts the server and the service together.

Domain logic (posting to a ledger, a credit check, e-invoicing) lives in a
side service, not in HydroGo. A type can make a change wait for it:

```yaml
hooks:
  - {on: transition, to: posted, service: ledger}    # state steps (from/to optional)
  - {on: create, service: credit-check, fail_open: true}
  - {on: delete, service: ledger}                    # also: update
```

The services are defined by the operator, never by a content type, so a
content-type author cannot make the server call arbitrary URLs. In
`config.yaml`:

```yaml
hooks:
  - id: ledger
    url: http://127.0.0.1:9100/hydro      # may be a private address
    secret_env: LEDGER_HOOK_SECRET        # at least 16 characters
    timeout: 5s                           # 100ms to 10s
```

HydroGo refuses to start when a type names a service that is not defined.
Before the change is saved it sends one POST with the webhook signature
headers (`X-Hydro-Signature`, `X-Hydro-Timestamp`, `Idempotency-Key`,
`X-Hydro-Event: hook.<type>.<on>`) and the body
`{"data": {"type", "on", "id", "from", "to", "actor", "fields"}}`. `fields` is the submitted record on create and update, and the stored record on a state step and on delete, so the service can judge what is being changed.
The answer decides: 2xx saves; 4xx rejects the change with 422 and the
service's `{"message": "..."}`; a timeout, a redirect, a 5xx or an
unreachable service rejects it with 503 (fail closed), except for
`fail_open: true`, which lets the change through. In safe mode no hook is
reachable. Hooks run before the change and outside its transaction, so the
service judges what was submitted; versions still guard the save. In a
`_batch` all hooks run first, before the transaction (with `$ref:N` values
unresolved). A list read at `limit=100` may report `has_more` when exactly 100 records matched. On MySQL, concurrent writes to lines of one rolled-up parent can answer 409 (the retry cannot see the other commit under REPEATABLE READ); retry the request. Keep the service fast and idempotent: a change may be retried.

### Schedules

A hook service can also be called on a clock, to run nightly checks or
close periods. Add `schedules` to the service in `config.yaml`:

```yaml
hooks:
  - id: ledger
    url: http://127.0.0.1:9100/hydro
    secret_env: LEDGER_HOOK_SECRET
    schedules:
      - {name: overdue-check, cron: "0 2 * * *"}   # every day at 02:00 UTC
```

At each matching minute (five-field cron, UTC) HydroGo sends the service a
signed request with `X-Hydro-Event: hook.schedule.<name>` and
`{"data": {"type": "schedule", "on": "<name>", "fields": {"at": "<minute>"}}}`.
The service then does its work, typically by calling the admin API with its
service-account token. A call that is still running is not started again,
minutes missed while the server was down are not caught up, and every server
instance fires its own calls, so run one instance per schedule (or make the
service idempotent per `at`). Failures are logged as warnings.

## Events: tell a side service afterwards

Hooks ask before a change; events report it afterwards. Subscribe a webhook to
`content.created`, `content.updated` or `content.deleted` in `config.yaml`:

```yaml
webhooks:
  - id: warehouse
    url: https://example.com/hydro-events
    topics: [content.created, content.updated, content.deleted]
```

Every record change then writes an event in the same transaction as the
record (so a rolled-back change sends nothing), and a background worker
delivers it as a signed POST with retries and a dead-letter table. The event
carries `topic`, `aggregate_id` (`<type>/<record id>`) and `payload_version`
1, not the record: read the record through the API. Delivery is at least
once, so make the receiver idempotent (the `Idempotency-Key` header is the
event id). Nothing is written while no webhook subscribes to a content event.
Works in every preset, with or without pages.

## The erp-lite preset

`hydro new --preset erp-lite` starts a back office for small trade
businesses: `products`, `warehouses`, `accounts` (customers and suppliers),
`sales_orders` with `order_lines`, `invoices` with `invoice_lines`, and
`payments`. It is a starting point to edit, not an accounting system:

- Documents are numbered without gaps (`SO-2026-00001`, `INV-…`, `PAY-…`).
- Money has two decimals, line totals and document totals are computed on
  the server (`quantity * unit_price`, `subtotal - discount + tax`).
- Orders and invoices have state machines. Posting, voiding, fulfilling and
  cancelling need `erp.invoices.post`, `erp.invoices.void`, `erp.orders.fulfil`
  and `erp.orders.cancel`; admins hold them, give them to others per user (or
  to a service account).
- A posted, paid or void invoice and a closed order cannot be edited.
- Create a document and its lines in one `_batch` request (`"order":
  "$ref:0"`), so a failed line saves nothing; the totals follow the lines.

Order and invoice subtotals and taxes are totalled from their lines by the
server (`rollup`), and the lines of a posted invoice are locked with it.
Books are closed by adding a `period_closings` record (needs
`erp.periods.close`): orders, invoices and payments dated on or before the
latest closing date can no longer be created, changed, moved on a state step
or deleted, and closings themselves cannot be edited or removed.

What it deliberately leaves to you or to a side service: there is no stock
ledger or accounting journal. Add those as a service that is called
through `hooks` (for example `on: transition, to: posted`) and works through
a service account.

## Rollups: totals from related records

```yaml
# invoices.yaml
- {id: subtotal, label: Subtotal, kind: number, decimals: 2, rollup: {from: invoice_lines, via: invoice, sum: line_total}}
- {id: total, label: Total, kind: number, decimals: 2, computed: "subtotal + tax"}
```

`from` is the type holding the lines, `via` its single relation field that
points back at this type, `sum` the number field to add up (leave it out to
count). The field is read-only: clients cannot set it. The server recalculates
it, and the computed fields that read it, in the same transaction as every
create, update, delete or move of a line to another parent, so it is never
stale. Declare rollups before the computed fields that use them.

A line cannot be changed while its parent is locked by a readonly rule (a
posted invoice): that would change the parent's total, so the change is
refused like any edit of the locked parent. every line write also rewrites its parent (its version goes up). On
PostgreSQL concurrent writes to the lines of one parent queue on the parent
row; MySQL's default isolation may leave a total briefly stale if two lines of
one parent are written at the same moment, and the next line change corrects
it (MySQL is not exercised by the test suite here).

## Period lock

```yaml
period_lock: {field: issue_date, closings: period_closings, through: closed_through}
```

Records whose `field` (a date) is on or before the latest `through` date in
the `closings` type can no longer be created, changed, moved on a state step
(including voiding) or deleted, and a date cannot be edited into a closed
period. Closing a period is adding a record to the closings type, so who may
close is that type's `permissions`; make it append-only with
`rules: [{when: "true", readonly: true}]` (see `content-types/erp/`). Startup
fails if `field` is not a date field of the type or `closings`/`through`
do not exist. Totals the server rewrites on a parent because a line changed
(rollups) are not checked against the period: lock the parent with a readonly
rule too.

## Calendars and slot conflicts

```yaml
views:
  calendar:
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
    title_field: title
    released_states: [cancelled]
```

A calendar books records into half-open slots `[starts_at, ends_at)` per
resource and refuses a write whose slot overlaps another record (409
`calendar_conflict`). Every write path shares the guard, in one transaction:
the admin API, the admin and public batch endpoints, revisions and the amend
workflow. A calendar update needs the record `version` (409
`calendar_version_required` when it is missing), and a write needs an
`Idempotency-Key` header or a payload `idempotency_key`, so a retried request
replays instead of double-booking.

`released_states` gives a slot back: a record in one of those states no longer
blocks it, so a cancelled reservation can be booked again. Each entry must be a
state of the type's state machine, terminal (no transition leaves it) and not
the initial state. The public API has no place to send a record version, so a
public update of a calendar record always fails closed with 409
`calendar_version_required`; use the admin API for updates.

## Declarative Confirmations, Styles & Field UX

Content-type YAML can declare confirmation prompts, semantic button styles,
multi-language labels, helper text, placeholders, and default values without
writing custom frontend code:

```yaml
fields:
  - id: currency
    label: Currency
    labels: { en: Currency, tr: Para Birimi }
    help: Billing currency used for line totals.
    helps: { en: Billing currency used for line totals., tr: Kalem toplamlarında kullanılan para birimi. }
    placeholder: TRY
    placeholders: { en: TRY, tr: TRY }
    default: TRY
    kind: select
    options: [TRY, USD, EUR]

states:
  field: status
  initial: draft
  transitions:
    - from: approved
      to: void
      label: Void Invoice
      labels: { en: Void Invoice, tr: Faturayı İptal Et }
      style: danger
      confirm:
        title: "Void this invoice?"
        titles: { en: "Void this invoice?", tr: "Bu fatura iptal edilsin mi?" }
        message: This action cannot be undone.
        messages: { en: This action cannot be undone., tr: Bu işlem geri alınamaz. }
        button: Void Invoice
        buttons: { en: Void Invoice, tr: Faturayı İptal Et }
        style: danger
        require_text: VOID

actions:
  - id: archive
    label: Archive
    labels: { en: Archive, tr: Arşivle }
    scope: bulk
    workflow: archive_record
    confirm: true # shorthand boolean, or full mapping as above
```

- `style` accepts `default`, `primary`, or `danger` on `actions`, `states.transitions`, and `conversions`.
- `confirm` accepts either `true`/`false` or a mapping with `title`/`titles`, `message`/`messages`, `button`/`buttons`, `style` (`primary` | `danger`), and optional `require_text` (typed confirmation gate). Unknown keys are rejected loudly.
- `default` is rejected on server-managed or unique fields (`sequence`, `computed`, `rollup`, `lines`, `attachment`, `unique`, `read_only`, and the `states.field`).
- `hydro i18n check` audits `help`/`helps`, `placeholder`/`placeholders`, action/transition `label`/`labels`, and `confirm` `title`/`message`/`button` locale maps alongside field and view labels.

## Line-item discounts, VAT/withholding, and FX locking

Master-detail `lines` fields support optional exact `*big.Rat` tax, discount, and withholding calculations (zero `float64` arithmetic) when `total_field`, `quantity_field`, and `unit_price_field` are configured:

- Row input rate fields (`0`–`100`): `discount_pct_field`, `tax_rate_field`, `withholding_rate_field`
- Row server-computed output fields (read-only): `net_total_field`, `tax_total_field`, `total_field`
- Parent server-computed rollup fields: `net_rollup_field`, `tax_rollup_field`, `withholding_rollup_field`, `rollup_field`

Formulas (rounded half away from zero to each field's `decimals`):

```text
grossBase   = quantity * unit_price
net         = grossBase * (100 - discount_pct) / 100
tax         = net * tax_rate / 100
withholding = tax * withholding_rate / 100
lineTotal   = net + tax - withholding
```

Top-level `fx_lock` converts a document amount into base currency with `*big.Rat` and locks `currency_field` + `fx_rate_field` once the record enters any listed state (amendments create a fresh unlocked draft):

```yaml
fx_lock:
  currency_field: currency
  fx_rate_field: fx_rate
  amount_field: grand_total
  base_amount_field: base_total
  lock_states: [issued]
```
