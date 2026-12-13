# External Go Plugin + App Pack Starter

Build custom domain logic, custom SQL tables (`ext_<namespace>_*`), hooks, and authenticated endpoints **without forking `github.com/hydrohq/hydrogo`**.

## What is included

- `plugin.go`: uses the public `github.com/hydrohq/hydrogo` SDK (`New`, `RegisterMigration`, `OnBeforeRecordCreate`, `Route`, `RequireMember`).
- `plugin_test.go`: in-process verification of migrations, hooks, and registered routes.
- `hydro-pack.yaml` + `content-types/custom_items.yaml`: declarative schema pack validated via `hydro pack validate`.

## Commands

```bash
go test -race ./...
hydro pack validate .
```

When compiling a custom server binary in production, stamp `-X github.com/hydrohq/hydrogo/internal/release.CustomBuild=true` (or pass `--custom-build` to `hydro build`) so `/admin/system` locks against overwriting your custom binary with a stock release.
