# Content + Search + Realtime Starter Blueprint

Runnable editorial & knowledge-base starter demonstrating:

- SQL full-text search (`search.driver: sql`) over declarative fields marked `searchable: true`
- Draft/publish workflow (`drafts: true`), version history (`revisions: true`), and realtime SSE (`realtime: true`)
- Saved filter tabs (`views.tabs`) in Admin Studio with live tab counts
- Static pages, media library, and site settings enabled alongside collections

## Quickstart

```bash
hydro migrate --config config.yaml
hydro create-admin --config config.yaml --email admin@example.com
hydro serve --config config.yaml --dev
```

Useful endpoints once running:

- Public collection list & full-text search: `GET /api/v1/content/articles?q=hydrogo`
- Category filter: `GET /api/v1/content/articles?category=guides`
- Realtime stream: `GET /api/v1/content/articles/events`
