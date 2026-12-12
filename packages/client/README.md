# @hydrohq/client

Typed fetch client for the [HydroGo](https://github.com/hydrohq/hydrogo) REST API. No dependencies; works in browsers, Node 20+, Deno, Bun and edge runtimes.

```ts
import { createHydroGoClient } from "@hydrohq/client";

const hydro = createHydroGoClient("https://cms.example.com");

const page = await hydro.getPage("en", "about");
const posts = await hydro.listNews("en", 10);

// Fluent collection client for any content-types/*.yaml schema
const deals = hydro.collection<Deal>("deals");
const list = await deals.list({ filter: { amount: { gte: "100" } }, expand: ["company"], limit: 50 });
const one = await deals.get(list.data[0].id, { expand: ["company"] });

// Stream all pages automatically using keyset cursor pagination
for await (const deal of deals.iterate({ limit: 50 })) {
  console.log(deal.id);
}

// Full BaaS CRUD with row-level access rules
const created = await hydro.collection("messages").create({ text: "Hello", sender_id: "u1" }, { token: memberToken });
const updated = await hydro.collection("messages").update(created.id, { text: "Updated" }, { token: memberToken });
await hydro.collection("messages").delete(created.id, { token: memberToken });

// Realtime subscriptions via SSE
const unsubscribe = hydro.collection("messages").subscribe((event) => {
  console.log(`Live event ${event.action} on ${event.type}:`, event.record);
}, memberToken);

// Declarative full-text search across public & authorized collections (v0.14.0+)
const hits = await hydro.search({ q: "titanium bottle", collections: ["products"], limit: 10 });

// Auth-aware channel subscriptions over SSE or WebSocket with automatic reconnect (v0.14.1+)
const stopRealtime = hydro.realtime.subscribe(
  ["public:alerts", "member:mem_1"],
  (event) => console.log(event.topic, event.data),
  { transport: "ws", token: memberToken },
);

// Cleanup when unmounting
unsubscribe();
stopRealtime();
```

Errors are `HydroGoError` with `status`, `code`, `message` and `requestId` (quote the request id when reporting a problem). Requests time out after 15 s (`timeoutMs`, max 120 s), response bodies are size-capped, and member methods never send browser cookies.

The client is hand-written for the public surface; generated per-schema TypeScript types and helpers come from `hydro sdk generate --lang typescript`.

## Develop

```bash
npm ci && npm test
```

## Install / Publish

Not on npm yet. Every GitHub release carries a pre-built tarball that any package manager installs:

```bash
npm install https://github.com/hydrohq/hydrogo/releases/latest/download/hydrohq-client.tgz
```

Or generate a standalone typed SDK from your own server's content types:

```bash
hydro sdk generate --content-types-dir content-types --out ./sdk --lang typescript
```

Pre-publish verification runs automatically via `npm test` (`prepublishOnly`).
