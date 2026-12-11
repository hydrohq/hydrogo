# Custom Backend Example (`github.com/hydrohq/hydrogo`)

This standalone Go module demonstrates extending HydroGo using only its public root package (`github.com/hydrohq/hydrogo`):

- **Synchronous validation:** `OnBeforeMemberRegister` rejects uninvited domains with `hydrogo.Forbidden(...)`.
- **Record enrichment:** `OnBeforeRecordCreate` validates and enriches collection payloads before save.
- **Authenticated custom HTTP endpoint:** `app.Route(..., hydrogo.RequireMember(), ...)` with `hydrogo.MemberFromContext`, `DecodeJSON`, and `WriteData`.
- **Distributed cron job:** `app.Cron(...)` coordinated across instances by HydroGo's job lease store.

Build a single binary including your plugin module with:

```bash
hydro build --with ./examples/custom-backend --output ./bin/hydro-custom
```

Run the example tests:

```bash
go test ./...
```
