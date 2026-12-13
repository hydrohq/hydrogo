# 0041: Optional SHA-256 pinning for Admin extension assets

- Status: Accepted
- Date: 2026-12-13

## Context

An Admin extension ships ES modules that the admin SPA imports with
`import("/admin/ext/<id>/<entry>")`. The module runs with the signed-in staff
session, so anything that can write to the extension's asset root, or to the
disk behind it, can run code inside the admin. The route itself is public (the
browser fetches the module before it can prove a session), which is the
standard shape for a static asset, but it means the bytes are trusted on the
strength of the serving filesystem alone.

Browsers can enforce Subresource Integrity on `<script src=...>` and
`<link rel=stylesheet>`. A dynamic `import()` has no `integrity` option, and the
asset is same-origin, so the enforcement point has to be the server that hands
out those bytes.

## Decision

Add one opt-in config section, `admin_extension_integrity`:

- `enabled` (default `false`): verify every listed asset before it is written.
- `hashes`: `<extension id>/<file path>` → `sha256:<hex>` or the browser's
  `sha256-<base64>` spelling, parsed by `internal/assetintegrity`.
- `strict` (default `false`): also refuse a file with no pinned hash.

A failed verification answers `403` with a short message; the file body is
never written and the reason is logged. With `enabled: false` the handler is
byte-for-byte the previous behaviour, so no existing extension or deployment
changes. Setting `hashes` while `enabled` is false is a config error rather
than a silent no-op, and `enabled` without `hashes` is rejected too.

The admin app also gets one place for hand-built markup,
`admin/src/lib/security/html.ts` (allowlisted `sanitizeHtml`, `escapeHtml`,
`openPrintDocument`), and `tools/htmlguard` fails the check if `{@html}`,
`innerHTML`/`outerHTML` assignment, `insertAdjacentHTML` or `document.write`
appears anywhere else under `admin/src`.

## Consequences

- Operators who want tamper evidence can pin an extension without a code
  change; everyone else keeps the current zero-config path.
- Pinning is per file, so a release that touches one module only needs that
  hash updated. `strict` is the fail-closed mode once a set is complete.
- The digest is checked on every request, so the extra cost is one SHA-256 of
  the file already read from the embedded filesystem.
- `tools/htmlguard` will reject a future hand-written HTML sink; the way
  forward is to build nodes, or extend the allowlist in the sanitizer helper.
