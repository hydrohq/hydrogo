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

When compiling a custom server binary in production, build it with `hydro build --with .` (or stamp `-ldflags "-X main.customBuild=true -X main.edition=custom"` with `go build`) so `/admin/system` locks against overwriting your custom binary with a stock release.
