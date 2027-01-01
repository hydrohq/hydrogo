import assert from "node:assert/strict";
import { HydroGoError, createHydroGoClient, MemoryAuthStore, LocalStorageAuthStore } from "../dist/hydrogo.js";
import {
  createCollectionQuery,
  createCollectionRecordQuery,
  createCollectionMutation,
  autoSyncRealtimeCollection,
  pageQueryOptions,
  newsListQueryOptions,
  newsItemQueryOptions,
} from "../dist/query.js";
import { themeTokensToCSSVars, themeTokensToStyleString } from "../dist/themes.js";

assert.throws(() => createHydroGoClient({ origin: "https://hydrogo.example", timeoutMs: 0 }), RangeError);
assert.throws(() => createHydroGoClient({ origin: "https://hydrogo.example", timeoutMs: 120001 }), RangeError);
assert.throws(() => createHydroGoClient({ origin: "javascript:alert(1)" }), RangeError);
assert.throws(() => createHydroGoClient({ origin: "https://user:pass@hydrogo.example" }), RangeError);

const timeoutClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  timeoutMs: 10,
  fetch: async (_url, init) => await new Promise((_resolve, reject) => {
    init?.signal?.addEventListener("abort", () => reject(init.signal.reason), { once: true });
  }),
});
await assert.rejects(() => timeoutClient.listNews(), (error) => error?.name === "AbortError" || error?.name === "TimeoutError");

const externalAbort = new AbortController();
const externalClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  timeoutMs: 120,
  fetch: async (_url, init) => await new Promise((_resolve, reject) => {
    init?.signal?.addEventListener("abort", () => reject(init.signal.reason), { once: true });
  }),
});
const externalRequest = externalClient.listNews("tr", 1, { signal: externalAbort.signal });
const cancelReason = new Error("caller-cancelled");
externalAbort.abort(cancelReason);
await assert.rejects(externalRequest, (error) => error === cancelReason);

let calls = 0;
const client = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url) => {
    calls++;
    assert.equal(url, "https://hydrogo.example/api/v1/news?locale=tr&limit=20");
    return new Response(JSON.stringify({ data: [{ id: "n1", locale: "tr", slug: "haber", title: "Haber", body: "", status: "published", revision: 1, published_revision: 1, updated_at: "2026-01-01T00:00:00Z" }], metadata: { limit: 20, has_more: false } }));
  },
});
const news = await client.listNews("tr");
assert.equal(news[0].id, "n1");
assert.equal(calls, 1);

const registrationClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    assert.equal(url, "https://hydrogo.example/api/v1/mobile/member/auth/register");
    assert.equal(init?.credentials, "omit");
    assert.equal(new Headers(init?.headers).get("content-type"), "application/json");
    return new Response(JSON.stringify({ access_token: "access", refresh_token: "refresh", token_type: "Bearer", expires_in: 900, expires_at: "2026-01-01T00:00:00Z" }), { status: 200 });
  },
});
const registered = await registrationClient.memberRegister({ email: "reader@example.test", password: "secret1234", device_id: "ios-1", platform: "ios" });
assert.equal(registered.token_type, "Bearer");

const errorClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async () => new Response(JSON.stringify({ code: "denied", message: "Access denied", request_id: "req-contract-1" }), { status: 403, headers: { "x-request-id": "req-contract-1" } }),
});
await assert.rejects(() => errorClient.listNews(), (error) => {
  assert.ok(error instanceof HydroGoError);
  assert.equal(error.code, "denied");
  assert.equal(error.requestId, "req-contract-1");
  assert.equal(error.message, "Access denied");
  return true;
});

let requestedUrl = "";
const contentClient = createHydroGoClient({
  origin: "https://hydrogo.example/",
  fetch: async (url) => { requestedUrl = String(url); return new Response(JSON.stringify({ data: [{ id: "a" }], metadata: { limit: 5, has_more: false } })); },
});
const faq = await contentClient.listContent("faq", { limit: 5, search: "refund", filter: { category: "billing" } });
assert.equal(faq.data[0].id, "a");
assert.equal(requestedUrl, "https://hydrogo.example/api/v1/content/faq?limit=5&search=refund&filter%5Bcategory%5D=billing");
await assert.rejects(async () => contentClient.listContent("faq", { limit: 0 }), RangeError);

const pagedClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url) => { requestedUrl = String(url); return new Response(JSON.stringify({ data: [], metadata: { limit: 10, offset: 20, has_more: true } })); },
});
const page2 = await pagedClient.listNewsPage("en", 10, 20);
assert.equal(page2.metadata.has_more, true);
assert.equal(requestedUrl, "https://hydrogo.example/api/v1/news?locale=en&limit=10&offset=20");
assert.equal(pagedClient.mediaUrl("a b"), "https://hydrogo.example/media/a%20b");
await assert.rejects(async () => pagedClient.listNewsPage("en", 10, -1), RangeError);

const oversized = new Uint8Array(2 * 1024 * 1024 + 1);
const boundedClient = createHydroGoClient({ origin: "https://hydrogo.example", fetch: async () => new Response(oversized) });
await assert.rejects(() => boundedClient.listNews(), (error) => {
  assert.ok(error instanceof HydroGoError);
  assert.equal(error.code, "response_too_large");
  return true;
});

console.log("PASS: headless client contract smoke");

const listClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url) => {
    const query = new URL(url).searchParams;
    assert.equal(query.get("after"), "cursor-1");
    assert.equal(query.get("expand"), "company,partners");
    assert.equal(query.get("filter[status]"), "open");
    assert.equal(query.get("filter[amount][gte]"), "100");
    assert.equal(query.get("filter[amount][lt]"), "900");
    return new Response(JSON.stringify({ data: [], metadata: { limit: 10, has_more: true, next_cursor: "cursor-2" } }));
  },
});
const listed = await listClient.listContent("deals", { limit: 10, after: "cursor-1", expand: ["company", "partners"], filter: { status: "open", amount: { gte: "100", lt: "900" } } });
assert.equal(listed.metadata.next_cursor, "cursor-2");

// Test BaaS mutations and realtime
const crudClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    const urlStr = String(url);
    if (init?.method === "POST" && urlStr.endsWith("/api/v1/content/messages")) {
      assert.equal(init?.headers?.["Authorization"], "Bearer test_token");
      const body = JSON.parse(String(init.body));
      assert.equal(body.text, "hello");
      return new Response(JSON.stringify({ data: { id: "msg_1", text: "hello" } }));
    }
    if (init?.method === "PUT" && urlStr.endsWith("/api/v1/content/messages/msg_1")) {
      assert.equal(init?.headers?.["Authorization"], "Bearer test_token");
      const body = JSON.parse(String(init.body));
      assert.equal(body.text, "updated");
      return new Response(JSON.stringify({ data: { id: "msg_1", text: "updated" } }));
    }
    if (init?.method === "DELETE" && urlStr.endsWith("/api/v1/content/messages/msg_1")) {
      return new Response(JSON.stringify({ data: { id: "msg_1", deleted: true } }));
    }
    throw new Error(`unexpected request: ${init?.method} ${urlStr}`);
  },
});

const created = await crudClient.createContent("messages", { text: "hello" }, "test_token");
assert.equal(created.id, "msg_1");
assert.equal(created.text, "hello");

const updated = await crudClient.updateContent("messages", "msg_1", { text: "updated" }, "test_token");
assert.equal(updated.text, "updated");

await crudClient.deleteContent("messages", "msg_1");

// Test realtime subscription parsing
let receivedEvent = null;
const streamClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    assert.equal(String(url), "https://hydrogo.example/api/v1/content/messages/subscribe");
    assert.equal(init?.headers?.["Accept"], "text/event-stream");
    const stream = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode(": connected\n\ndata: {\"action\":\"create\",\"type\":\"messages\",\"record\":{\"id\":\"m1\",\"text\":\"realtime message\"}}\n\n"));
        controller.close();
      },
    });
    return new Response(stream, { headers: { "Content-Type": "text/event-stream" } });
  },
});

const unsubscribe = streamClient.subscribeContent("messages", (event) => {
  receivedEvent = event;
});

await new Promise((resolve) => setTimeout(resolve, 50));
assert.ok(receivedEvent);
assert.equal(receivedEvent.action, "create");
assert.equal(receivedEvent.record.text, "realtime message");
unsubscribe();

// Test realtime subscription with reconnect, backoff, and Last-Event-ID
let connectionStates = [];
let connectionAttempts = 0;
let receivedLastEventIdHeader = null;
const reconnectEvents = [];

const reconnectClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    connectionAttempts++;
    if (connectionAttempts === 1) {
      // First connection emits event 1 and then terminates
      const stream = new ReadableStream({
        start(controller) {
          controller.enqueue(new TextEncoder().encode(": connected\n\nid: evt-101\ndata: {\"action\":\"create\",\"type\":\"messages\",\"record\":{\"id\":\"m1\",\"text\":\"first msg\"}}\n\n"));
          controller.close();
        },
      });
      return new Response(stream, { headers: { "Content-Type": "text/event-stream" } });
    } else {
      // Second connection receives Last-Event-ID and sends event 2
      receivedLastEventIdHeader = init?.headers?.["Last-Event-ID"];
      let streamCtrl;
      init?.signal?.addEventListener("abort", () => {
        try { streamCtrl?.close(); } catch {}
      });
      const stream = new ReadableStream({
        start(controller) {
          streamCtrl = controller;
          controller.enqueue(new TextEncoder().encode(": connected\n\nid: evt-102\ndata: {\"action\":\"create\",\"type\":\"messages\",\"record\":{\"id\":\"m2\",\"text\":\"replayed msg\"}}\n\n"));
        },
      });
      return new Response(stream, { headers: { "Content-Type": "text/event-stream" } });
    }
  },
});

const unsubReconnect = reconnectClient.subscribeContent("messages", (event) => {
  reconnectEvents.push(event);
}, {
  minBackoffMs: 20,
  maxBackoffMs: 50,
  onStateChange: (state) => {
    connectionStates.push(state);
  },
});

await new Promise((resolve) => setTimeout(resolve, 300));
unsubReconnect();

assert.equal(connectionAttempts, 2, "Expected 2 connection attempts (initial + reconnect)");
assert.equal(receivedLastEventIdHeader, "evt-101", "Expected Last-Event-ID header to carry last seen event id");
assert.equal(reconnectEvents.length, 2, "Expected 2 events across connections");
assert.equal(reconnectEvents[0].record.id, "m1");
assert.equal(reconnectEvents[1].record.id, "m2");
assert.ok(connectionStates.includes("connecting"));
assert.ok(connectionStates.includes("connected"));
assert.ok(connectionStates.includes("reconnecting"));
assert.ok(connectionStates.includes("disconnected"));

// -------------------------------------------------------------
// Issue #397: Stateful AuthStore & Fluent Collection API Tests
// -------------------------------------------------------------

// 1. MemoryAuthStore unit test
const store = new MemoryAuthStore();
assert.equal(store.isValid, false);
assert.equal(store.token, "");
assert.equal(store.model, null);

let changeCount = 0;
let lastChangeToken = "";
const unsubChange = store.onChange((token, model) => {
  changeCount++;
  lastChangeToken = token;
});

const sampleMember = {
  id: "m-123",
  email: "test@example.com",
  active: true,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

store.save("sample-token", sampleMember);
assert.equal(store.isValid, true);
assert.equal(store.token, "sample-token");
assert.equal(store.model?.email, "test@example.com");
assert.equal(changeCount, 1);
assert.equal(lastChangeToken, "sample-token");

store.clear();
assert.equal(store.isValid, false);
assert.equal(store.token, "");
assert.equal(store.model, null);
assert.equal(changeCount, 2);

unsubChange();
store.save("another-token", sampleMember);
assert.equal(changeCount, 2, "Unsubscribed callback should not receive notifications");

// 2. Automatic Token Injection with custom AuthStore
const authStore = new MemoryAuthStore("auto-injected-token", sampleMember);
let inspectedHeaders = null;

const fluentClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  authStore,
  fetch: async (url, init) => {
    inspectedHeaders = init?.headers;
    if (url.endsWith("/api/v1/content/messages") && init?.method === "POST") {
      return new Response(JSON.stringify({ data: { id: "msg-1", text: "Hello" } }));
    }
    if (url.endsWith("/api/v1/content/messages/msg-1") && init?.method === "PUT") {
      return new Response(JSON.stringify({ data: { id: "msg-1", text: "Updated" } }));
    }
    if (url.endsWith("/api/v1/content/messages/msg-1") && init?.method === "DELETE") {
      return new Response(JSON.stringify({ data: { id: "msg-1" } }));
    }
    if (url.endsWith("/api/v1/content/messages/msg-1")) {
      return new Response(JSON.stringify({ data: { id: "msg-1", text: "Hello" } }));
    }
    if (url.includes("/api/v1/content/messages") && (!init?.method || init.method === "GET")) {
      return new Response(JSON.stringify({ data: [{ id: "msg-1", text: "Hello" }], metadata: { limit: 20, has_more: false } }));
    }
    return new Response(JSON.stringify({}), { status: 404 });
  },
});

// Fluent collection tests
const messages = fluentClient.collection("messages");
assert.equal(messages.collectionName, "messages");

// Create with automatic token injection
const fluentCreated = await messages.create({ text: "Hello" });
assert.equal(fluentCreated.id, "msg-1");
assert.equal(inspectedHeaders["Authorization"], "Bearer auto-injected-token");

// Update with automatic token injection
const fluentUpdated = await messages.update("msg-1", { text: "Updated" });
assert.equal(fluentUpdated.text, "Updated");
assert.equal(inspectedHeaders["Authorization"], "Bearer auto-injected-token");

// Delete with automatic token injection
await messages.delete("msg-1");
assert.equal(inspectedHeaders["Authorization"], "Bearer auto-injected-token");

// Explicit token overrides authStore
await messages.create({ text: "Override" }, "explicit-override-token");
assert.equal(inspectedHeaders["Authorization"], "Bearer explicit-override-token");

// List and Get
const list = await messages.list();
assert.equal(list.data.length, 1);
const item = await messages.get("msg-1");
assert.equal(item.id, "msg-1");

// 3. auth.loginMember and auth.logout integration
const authClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    if (url.endsWith("/api/v1/mobile/member/auth/login")) {
      return new Response(JSON.stringify({
        access_token: "login-access-token",
        refresh_token: "login-refresh-token",
        token_type: "Bearer",
        expires_in: 900,
        expires_at: "2026-01-01T00:00:00Z",
      }));
    }
    if (url.endsWith("/api/v1/mobile/member/me")) {
      return new Response(JSON.stringify({
        id: "m-logged-in",
        email: "login@example.test",
        active: true,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-01-01T00:00:00Z",
      }));
    }
    if (url.endsWith("/api/v1/mobile/member/auth/revoke")) {
      return new Response(null, { status: 204 });
    }
    return new Response(null, { status: 404 });
  },
});

assert.equal(authClient.auth.isValid, false);
const loginResult = await authClient.auth.loginMember({
  email: "login@example.test",
  password: "password123",
  device_id: "test-device",
  platform: "node",
});

assert.equal(loginResult.tokens.access_token, "login-access-token");
assert.equal(loginResult.profile.id, "m-logged-in");
assert.equal(authClient.auth.isValid, true);
assert.equal(authClient.auth.token, "login-access-token");
assert.equal(authClient.auth.model?.email, "login@example.test");

await authClient.auth.logout();
assert.equal(authClient.auth.isValid, false);
assert.equal(authClient.auth.token, "");
assert.equal(authClient.auth.model, null);

// 4. Unified mobile auth + push device registry endpoints (#173)
const mobileCalls = [];
const mobileClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    mobileCalls.push({ url: String(url), method: init?.method || "GET", headers: init?.headers || {} });
    if (String(url).endsWith("/api/v1/auth/mobile/login")) {
      return new Response(JSON.stringify({ access_token: "mat_test123", refresh_token: "mrt_test123", token_type: "Bearer", expires_in: 900, expires_at: "2026-12-14T18:00:00Z" }));
    }
    if (String(url).endsWith("/api/v1/auth/mobile/refresh")) {
      return new Response(JSON.stringify({ access_token: "mat_test456", refresh_token: "mrt_test456", token_type: "Bearer", expires_in: 900, expires_at: "2026-12-14T18:15:00Z" }));
    }
    if (String(url).endsWith("/api/v1/auth/mobile/logout")) {
      return new Response(null, { status: 204 });
    }
    if (String(url).endsWith("/api/v1/push/devices") && init?.method === "POST") {
      return new Response(JSON.stringify({ data: { device: { id: "pdev_1", principal_type: "staff", principal_id: "u1", platform: "apns", device_name: "iPhone", last_seen_at: "2026-12-14T17:00:00Z", created_at: "2026-12-14T17:00:00Z" } } }), { status: 201 });
    }
    if (String(url).endsWith("/api/v1/push/devices/pdev_1") && init?.method === "DELETE") {
      return new Response(null, { status: 204 });
    }
    return new Response(null, { status: 404 });
  },
});

const mobPair = await mobileClient.auth.loginMobile({
  email: "staff@example.test",
  password: "secret",
  device_id: "ios-1",
  platform: "ios",
});
assert.equal(mobPair.access_token, "mat_test123");
const mobRotated = await mobileClient.auth.refresh(mobPair.refresh_token);
assert.equal(mobRotated.access_token, "mat_test456");
const pushDev = await mobileClient.push.registerDevice(mobRotated.access_token, {
  platform: "apns",
  token: "apns-token-1234567890123456",
  device_name: "iPhone",
});
assert.equal(pushDev.id, "pdev_1");
await mobileClient.push.unregisterDevice(mobRotated.access_token, pushDev.id);
await mobileClient.auth.logoutMobile(mobRotated.access_token, "ios-1");
assert.equal(mobileCalls.length, 5);

// -------------------------------------------------------------
// Issue #409: TanStack Query Hooks & Auto-Invalidation Tests
// -------------------------------------------------------------

// 1. Query options generation
const queryClientMock = {
  invalidated: [],
  invalidateQueries(filters) {
    this.invalidated.push(filters.queryKey);
  },
};

const qOpts = createCollectionQuery(fluentClient, "messages", { limit: 10 });
assert.deepEqual(qOpts.queryKey, ["hydrogo", "content", "messages", "list", { limit: 10 }]);
const qRes = await qOpts.queryFn();
assert.equal(qRes.data.length, 1);

const rOpts = createCollectionRecordQuery(fluentClient, "messages", "msg-1");
assert.deepEqual(rOpts.queryKey, ["hydrogo", "content", "messages", "record", "msg-1", ""]);
const rRes = await rOpts.queryFn();
assert.equal(rRes.id, "msg-1");

// 2. Mutation options generation & cache invalidation
const mutationOpts = createCollectionMutation(fluentClient, "messages", queryClientMock);

const mutatedCreate = await mutationOpts.mutationFn({
  action: "create",
  data: { text: "New from mutation" },
});
assert.equal(mutatedCreate.id, "msg-1");
await mutationOpts.onSuccess();
assert.equal(queryClientMock.invalidated.length, 1);
assert.deepEqual(queryClientMock.invalidated[0], ["hydrogo", "content", "messages"]);

// 3. Realtime auto-invalidation
let sseStreamCtrl;
const sseClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url) => {
    if (url.includes("/api/v1/content/messages/subscribe")) {
      const stream = new ReadableStream({
        start(controller) {
          sseStreamCtrl = controller;
          controller.enqueue(
            new TextEncoder().encode(
              ": connected\n\nid: evt-sync-1\ndata: {\"action\":\"update\",\"type\":\"messages\",\"record\":{\"id\":\"msg-42\",\"text\":\"Live update\"}}\n\n"
            )
          );
        },
      });
      return new Response(stream, { headers: { "Content-Type": "text/event-stream" } });
    }
    return new Response(null, { status: 404 });
  },
});

const realtimeQueryMock = {
  invalidated: [],
  invalidateQueries(filters) {
    this.invalidated.push(filters.queryKey);
  },
};

const unsubAutoSync = autoSyncRealtimeCollection(sseClient, "messages", realtimeQueryMock);

// Wait for event to arrive
await new Promise((resolve) => setTimeout(resolve, 50));
unsubAutoSync();
try { sseStreamCtrl?.close(); } catch {}

assert.ok(
  realtimeQueryMock.invalidated.some((key) => key[0] === "hydrogo" && key[2] === "messages"),
  "Expected collection query key to be invalidated on SSE event"
);
assert.ok(
  realtimeQueryMock.invalidated.some((key) => key[0] === "hydrogo" && key[2] === "messages" && key[3] === "record" && key[4] === "msg-42"),
  "Expected specific record query key to be invalidated on SSE event"
);

// 4. Ergonomic string origin shorthand, expand on get, options-object mutations, and iterate()
const shorthandClient = createHydroGoClient("https://hydrogo.example");
assert.equal(shorthandClient.mediaUrl("photo.webp"), "https://hydrogo.example/media/photo.webp");

let seenUrls = [];
let seenHeaders = [];
let iterateCalls = 0;
const ergonomicClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    seenUrls.push(String(url));
    seenHeaders.push(new Headers(init?.headers));
    if (String(url).includes("/api/v1/content/articles/art-1")) {
      return new Response(JSON.stringify({ data: { id: "art-1", title: "One" } }));
    }
    if (init?.method === "POST") {
      return new Response(JSON.stringify({ data: { id: "art-2", title: "Created" } }));
    }
    if (init?.method === "PUT") {
      return new Response(JSON.stringify({ data: { id: "art-2", title: "Updated" } }));
    }
    if (init?.method === "DELETE") {
      return new Response(null, { status: 204 });
    }
    iterateCalls++;
    if (iterateCalls === 1) {
      return new Response(JSON.stringify({
        data: [{ id: "a1" }, { id: "a2" }],
        metadata: { limit: 2, has_more: true, next_cursor: "cur-2" },
      }));
    }
    return new Response(JSON.stringify({
      data: [{ id: "a3" }],
      metadata: { limit: 2, has_more: false },
    }));
  },
});

const articles = ergonomicClient.collection("articles");
const single = await articles.get("art-1", { locale: "en", expand: ["author"] });
assert.equal(single.id, "art-1");
assert.equal(seenUrls[0], "https://hydrogo.example/api/v1/content/articles/art-1?locale=en&expand=author");

const createdArt = await articles.create({ title: "Created" }, { token: "tok_opt" });
assert.equal(createdArt.id, "art-2");
assert.equal(seenHeaders[1].get("authorization"), "Bearer tok_opt");

const updatedArt = await articles.update("art-2", { title: "Updated" }, { token: "tok_opt" });
assert.equal(updatedArt.title, "Updated");
await articles.delete("art-2", { token: "tok_opt" });

const iteratedIds = [];
for await (const rec of articles.iterate({ limit: 2 })) {
  iteratedIds.push(rec.id);
}
assert.deepEqual(iteratedIds, ["a1", "a2", "a3"]);
console.log("PASS: fluent collection & iterate contract");

// --- v0.14.1: Declarative search + Auth-aware realtime (SSE + WebSocket) ---
let seenSearchUrl = "";
let seenSearchAuth = "";
const searchClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (url, init) => {
    seenSearchUrl = String(url);
    seenSearchAuth = new Headers(init?.headers).get("authorization") ?? "";
    return new Response(JSON.stringify({
      data: [
        {
          collection_id: "products",
          record_id: "prod_1",
          locale: "en",
          status: "published",
          score: 1.8,
          title: "Titanium Flask",
          snippet: "Ultralight bottle",
          updated_at: "2026-12-12T10:00:00Z",
        },
      ],
      meta: { total: 1, limit: 10, offset: 0 },
    }));
  },
});

await assert.rejects(() => searchClient.search({ q: "   " }), RangeError);
await assert.rejects(() => searchClient.search({ q: "ok", limit: 101 }), RangeError);
const searchRes = await searchClient.search({
  q: "titanium",
  collections: ["products", "articles"],
  locale: "en",
  limit: 10,
  offset: 0,
  token: "member_tok_1",
});
assert.equal(seenSearchUrl, "https://hydrogo.example/api/v1/search?q=titanium&collections=products%2Carticles&locale=en&limit=10&offset=0");
assert.equal(seenSearchAuth, "Bearer member_tok_1");
assert.equal(searchRes.metadata.total, 1);
assert.equal(searchRes.data[0].record_id, "prod_1");

// Realtime SSE subscription + Last-Event-ID reconnect replay
let sseCalls = 0;
let reconnectLastId = "";
const receivedSSE = [];
const encoder = new TextEncoder();
const sseRealtimeClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async (_url, init) => {
    sseCalls++;
    const hdrs = new Headers(init?.headers);
    if (sseCalls === 2) {
      reconnectLastId = hdrs.get("last-event-id") ?? "";
      const body = new ReadableStream({
        start(ctrl) {
          ctrl.enqueue(encoder.encode('id: ev_2\ndata: {"id":"ev_2","topic":"public:alerts","time":"2026-12-12T10:00:01Z","data":{"n":2}}\n\n'));
        },
      });
      return new Response(body, { status: 200 });
    }
    const body = new ReadableStream({
      start(ctrl) {
        ctrl.enqueue(encoder.encode('id: ev_1\ndata: {"id":"ev_1","topic":"public:alerts","time":"2026-12-12T10:00:00Z","data":{"n":1}}\n\n'));
        ctrl.close();
      },
    });
    return new Response(body, { status: 200 });
  },
});

const stopSSE = sseRealtimeClient.realtime.subscribe(
  ["public:alerts", "staff:commerce"],
  (ev) => receivedSSE.push(ev),
  { token: "tok_sse", minBackoffMs: 10, maxBackoffMs: 20 },
);
await new Promise((r) => setTimeout(r, 80));
stopSSE();
assert.equal(reconnectLastId, "ev_1");
assert.deepEqual(receivedSSE.map((e) => e.id), ["ev_1", "ev_2"]);

// Realtime WebSocket subscription + wss conversion + last_event_id replay
const wsSockets = [];
class MockWebSocket {
  constructor(url) {
    this.url = url;
    this.closed = false;
    wsSockets.push(this);
    queueMicrotask(() => {
      this.onopen?.({});
      this.onmessage?.({ data: JSON.stringify({ id: "wsev_1", topic: "member:m1", time: "2026-12-12T10:00:02Z", data: { paid: true } }) });
    });
  }
  close() {
    this.closed = true;
  }
}

const receivedWS = [];
const wsStates = [];
const stopWS = searchClient.realtime.subscribe(
  ["member:m1"],
  (ev) => receivedWS.push(ev),
  {
    transport: "ws",
    WebSocketImpl: MockWebSocket,
    onStateChange: (s) => wsStates.push(s),
    minBackoffMs: 5,
    maxBackoffMs: 10,
  },
);
await new Promise((r) => setTimeout(r, 20));
assert.equal(wsSockets[0].url, "wss://hydrogo.example/api/v1/realtime/ws?channels=member%3Am1");
assert.equal(receivedWS.length, 1);
assert.equal(receivedWS[0].id, "wsev_1");

// Simulate unexpected disconnect -> reconnect carries last_event_id=wsev_1
wsSockets[0].onclose?.({});
await new Promise((r) => setTimeout(r, 50));
assert.equal(wsSockets[1].url, "wss://hydrogo.example/api/v1/realtime/ws?channels=member%3Am1&last_event_id=wsev_1");
stopWS();
assert.equal(wsSockets[1].closed, true);
assert.ok(wsStates.includes("connected"));

// Edge & negative cases for search + realtime SDK
assert.throws(() => searchClient.realtime.subscribe([], () => {}), RangeError);
assert.throws(
  () => searchClient.realtime.subscribe(Array.from({ length: 17 }, (_, i) => `public:c${i}`), () => {}),
  RangeError,
);
const relClient = createHydroGoClient({ origin: "", fetch: async () => new Response("{}") });
assert.throws(
  () => relClient.realtime.subscribe("public:news", () => {}, { transport: "ws", WebSocketImpl: MockWebSocket }),
  RangeError,
);

let failingSSEAttempts = 0;
const retryStates = [];
const failingSSEClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async () => {
    failingSSEAttempts++;
    return new Response("down", { status: 503 });
  },
});
const stopFailSSE = failingSSEClient.realtime.subscribe(
  "public:news",
  () => {},
  {
    maxRetries: 1,
    minBackoffMs: 5,
    maxBackoffMs: 10,
    onStateChange: (s) => retryStates.push(s),
  },
);
await new Promise((r) => setTimeout(r, 80));
stopFailSSE();
assert.ok(failingSSEAttempts >= 2, `expected >= 2 attempts, got ${failingSSEAttempts}`);
assert.ok(retryStates.includes("reconnecting") && retryStates.includes("disconnected"));

// authStore token automatically forwarded + includeDrafts query param
let seenDraftUrl = "";
let seenStoreAuth = "";
const authedStore = new MemoryAuthStore("mem_stored_tok");
const draftSearchClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  authStore: authedStore,
  fetch: async (url, init) => {
    seenDraftUrl = String(url);
    seenStoreAuth = new Headers(init?.headers).get("authorization") ?? "";
    return new Response(JSON.stringify({ data: [], metadata: { total: 0, limit: 20, offset: 0 } }));
  },
});
await draftSearchClient.search({ q: "internal", includeDrafts: true });
assert.equal(seenDraftUrl, "https://hydrogo.example/api/v1/search?q=internal&include_drafts=true");
assert.equal(seenStoreAuth, "Bearer mem_stored_tok");
console.log("PASS: v0.14.1 search and realtime (SSE + WebSocket) SDK contract");





// --- v0.16 API/SDK parity additions ---
// Nested error envelope from staff mobile auth endpoints
const nestedErrorClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  fetch: async () => new Response(JSON.stringify({ error: { code: "UNAUTHORIZED", message: "Token expired", request_id: "req-nested-1" } }), { status: 401 }),
});
await assert.rejects(() => nestedErrorClient.listNews("tr"), (error) => {
  assert.ok(error instanceof HydroGoError);
  assert.equal(error.code, "UNAUTHORIZED");
  assert.equal(error.message, "Token expired");
  assert.equal(error.requestId, "req-nested-1");
  assert.ok(!String(error.message).includes("[object Object]"));
  return true;
});

const parityUrls = [];
const parityClient = createHydroGoClient({
  origin: "https://hydrogo.example",
  authStore: new MemoryAuthStore("member_addr_token"),
  fetch: async (url, init) => {
    const u = String(url);
    parityUrls.push({ url: u, method: init?.method || "GET", headers: new Headers(init?.headers), body: init?.body });
    if (u.includes("/api/v1/content/leads") && u.includes("aggregate=count")) {
      return new Response(JSON.stringify({ data: { items: [{ id: "l1" }], aggregates: [{ count: 4 }] }, metadata: { limit: 20, has_more: false } }));
    }
    if (u.endsWith("/api/v1/content/leads") && init?.method === "POST") {
      return new Response(JSON.stringify({ data: { id: "l1" } }));
    }
    if (u.endsWith("/batch") && init?.method === "POST") {
      // Real server envelope: {"data":{"results":[...],"count":N},"metadata":null}.
      return new Response(JSON.stringify({ data: { results: [{ id: "l1" }], count: 1 }, metadata: null }));
    }
    if (u.includes("/attachments") && init?.method === "POST") {
      return new Response(JSON.stringify({ data: { id: "att_1", content_type: "leads", record_id: "l1", field_id: "doc", filename: "a.txt", mime_type: "text/plain", size_bytes: 3, visibility: "private", created_at: "2026-12-14T00:00:00Z" } }), { status: 201 });
    }
    if (u.includes("/attachments") && init?.method === "DELETE") return new Response(null, { status: 204 });
    if (u.includes("/attachments") && (!init?.method || init.method === "GET")) {
      // The server returns {"data":[...],"metadata":null}; there is no total field.
      return new Response(JSON.stringify({ data: [{ id: "att_1" }], metadata: null }));
    }
    if (u.includes("/api/v1/search/autocomplete")) {
      return new Response(JSON.stringify({ items: [{ title: "News", kind: "news", locale: "en", slug: "news" }] }));
    }
    if (u.includes("/api/v1/mobile/auth/devices")) {
      return new Response(JSON.stringify({ devices: [{ device_id: "d1", device_name: "iPhone", platform: "ios", created_at: "2026-12-14T00:00:00Z", last_used_at: "2026-12-14T00:00:00Z", is_current: true }] }));
    }
    if (u.includes("/api/v1/mobile/auth/revoke")) return new Response(null, { status: 204 });
    if (u.endsWith("/api/v1/mobile/member/orders/o1")) {
      return new Response(JSON.stringify({ id: "o1", status: "paid" }));
    }
    if (u.includes("/api/v1/mobile/member/orders")) {
      return new Response(JSON.stringify({ orders: [{ id: "o1", status: "paid" }], limit: 100 }));
    }
    if (u.includes("/api/v1/admin/")) {
      if (init?.method === "DELETE") return new Response(null, { status: 204 });
      return new Response(JSON.stringify({ data: { ok: true } }));
    }
    return new Response(JSON.stringify({ data: { id: "x" } }));
  },
});

const agg = await parityClient.aggregateContent("leads", { aggregate: "count", group_by: "status", filter: { status: "open" } });
assert.equal(agg.items[0].id, "l1");
assert.deepEqual(agg.aggregates, [{ count: 4 }]);
assert.ok(parityUrls.at(-1).url.includes("filter[status]=open".replace("[", "%5B").replace("]", "%5D")) || parityUrls.at(-1).url.includes("filter%5Bstatus%5D=open"));
assert.ok(parityUrls.at(-1).url.includes("group_by=status"));

await parityClient.listContent("leads", { mine: true });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/content/leads?mine=1"));
assert.equal(parityUrls.at(-1).headers.get("authorization"), "Bearer member_addr_token");

await parityClient.createContent("leads", { title: "x" }, { idempotencyKey: "idem-1" });
assert.equal(parityUrls.at(-1).headers.get("idempotency-key"), "idem-1");
const batchRes = await parityClient.batchContent([{ op: "create", type: "leads", fields: { title: "x" } }], { token: "staff_t", idempotencyKey: "idem-b" });
assert.equal(batchRes[0].id, "l1");
const batchBody = JSON.parse(String(parityUrls.at(-1).body));
assert.deepEqual(batchBody.operations[0], { op: "create", type: "leads", fields: { title: "x" } });
assert.equal(batchBody.operations[0].record, undefined);
assert.equal(parityUrls.at(-1).headers.get("idempotency-key"), "idem-b");
assert.equal(parityUrls.at(-1).headers.get("authorization"), "Bearer staff_t");

const typeBatchRes = await parityClient.batchTypeContent("leads", [{ op: "update", type: "leads", id: "l1", fields: { title: "y" } }], { token: "staff_t" });
assert.equal(typeBatchRes[0].id, "l1");

const atts = await parityClient.listAttachments("leads", "l1");
assert.equal(atts.items.length, 1);
assert.equal(atts.items[0].id, "att_1");
assert.equal(atts.total, undefined);
const uploaded = await parityClient.uploadAttachment("leads", "l1", "doc", new Blob(["abc"]), "a.txt");
assert.equal(uploaded.id, "att_1");
await parityClient.deleteAttachment("leads", "l1", "att_1", { idempotencyKey: "del-1" });
assert.equal(parityUrls.at(-1).headers.get("idempotency-key"), "del-1");

const auto = await parityClient.searchAutocomplete("news", "en");
assert.equal(auto.items[0].slug, "news");
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/search/autocomplete?q=news&locale=en"));
await assert.rejects(() => parityClient.searchAutocomplete("n"), RangeError);

const devices2 = await parityClient.listMobileDevices("staff_token");
assert.equal(devices2[0].device_id, "d1");
assert.equal(parityUrls.at(-1).headers.get("authorization"), "Bearer staff_token");
await parityClient.revokeMobileDevice("staff_token", "d1");
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/mobile/auth/revoke"));
assert.deepEqual(JSON.parse(String(parityUrls.at(-1).body)), { device_id: "d1" });
await parityClient.revokeAllMobileDevices("staff_token");
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/mobile/auth/revoke-all"));

const memberOrders = await parityClient.memberOrders("member_token", 25);
assert.equal(memberOrders.orders[0].id, "o1");
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/mobile/member/orders?limit=25"));
const memberOrder = await parityClient.memberOrder("member_token", "o1");
assert.equal(memberOrder.id, "o1");

await parityClient.approvals.list({ status: "pending" });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/approvals?status=pending"));
await parityClient.approvals.approve("ap1", { note: "ok" }, { token: "staff_t" });
assert.equal(parityUrls.at(-1).headers.get("authorization"), "Bearer staff_t");
await parityClient.approvals.reject("ap1");
await parityClient.dashboards.list();
await parityClient.dashboards.get("dash1");
await parityClient.ledger.listAccounts();
await parityClient.ledger.postJournal({ lines: [] }, { idempotencyKey: "j-1" });
assert.equal(parityUrls.at(-1).headers.get("idempotency-key"), "j-1");
await parityClient.ledger.getStatement("acc1", { limit: 20 });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/ledger/accounts/acc1/statement?limit=20"));
await parityClient.ledger.reverseJournal("j1");
await parityClient.commerce.listOrders({ status: "paid" });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/commerce/orders?status=paid"));
await parityClient.commerce.refundOrder("o1", { reason: "damaged" });
await parityClient.commerce.listStock();
await parityClient.commerce.createDiscountCode({ code: "SAVE" });
await parityClient.commerce.invoicingStatus();
await parityClient.forms.list();
await parityClient.forms.create({ name: "Contact" });
await parityClient.forms.update("f1", { name: "Contact 2" });
await parityClient.forms.delete("f1");
const adminCount = parityUrls.filter((x) => x.url.includes("/api/v1/admin/")).length;
assert.ok(adminCount >= 18, `expected admin module calls, got ${adminCount}`);
console.log("PASS: v0.16 nested errors, aggregates, batch, attachments, mobile devices/orders, modules");

// v0.24.1 SDK hardening contracts: WS subprotocol bearer auth, authStore injection,
// downloadAttachment error JSON + x-request-id, ledger statements, stock params & themes.
let wsCapturedUrl = "";
let wsCapturedProtocols = [];
class MockWS {
  constructor(url, protocols) {
    wsCapturedUrl = url;
    wsCapturedProtocols = protocols;
  }
  close() {}
}
const unsubWS = parityClient.realtime.subscribe("staff:orders", () => {}, {
  transport: "ws",
  WebSocketImpl: MockWS,
});
assert.ok(!wsCapturedUrl.includes("token="), "WS URL must not leak bearer token");
assert.deepEqual(wsCapturedProtocols, ["hydrogo.realtime.v1", "hydrogo.bearer.member_addr_token"]);
unsubWS();

await parityClient.getContent("leads", "l1");
assert.equal(parityUrls.at(-1).headers.get("authorization"), "Bearer member_addr_token");
await parityClient.batchContent([{ op: "create", type: "leads", fields: { title: "a" } }]);
assert.equal(parityUrls.at(-1).headers.get("authorization"), "Bearer member_addr_token");
await parityClient.listAttachments("leads", "l1");
assert.equal(parityUrls.at(-1).headers.get("authorization"), "Bearer member_addr_token");

const errClient = createHydroGoClient({
  origin: "https://cms.example.test",
  authStore: new MemoryAuthStore("att_tok"),
  fetch: async () => new Response(JSON.stringify({ code: "forbidden", message: "denied" }), {
    status: 403,
    headers: { "x-request-id": "req_att_403" },
  }),
});
await assert.rejects(
  () => errClient.downloadAttachment("leads", "l1", "att_1"),
  (err) => err instanceof HydroGoError && err.status === 403 && err.code === "forbidden" && err.message === "denied" && err.requestId === "req_att_403",
);

await parityClient.ledger.reconcile({ account_id: "acc1", date: "2026-12-31" });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/ledger/reconcile?account_id=acc1&date=2026-12-31"));
await parityClient.ledger.trialBalance({ currency: "USD" });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/ledger/reports/trial-balance?currency=USD"));
await parityClient.ledger.aging({ kind: "ar", currency: "USD" });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/ledger/reports/aging?kind=ar&currency=USD"));
await parityClient.commerce.listStock(["v1", "v2"]);
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/commerce/stock?variant_ids=v1%2Cv2"));
await parityClient.commerce.lowStock({ threshold: 3 });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/commerce/stock/low?threshold=3"));
await parityClient.commerce.stockMovements("v1", { limit: 10 });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/admin/commerce/stock/v1/movements?limit=10"));
await parityClient.getThemes({ themePreview: "editorial" });
assert.ok(parityUrls.at(-1).url.endsWith("/api/v1/site/themes?theme_preview=editorial"));
console.log("PASS: v0.24.1 WS subprotocol auth, authStore injection, downloadAttachment errors, ledger/stock/themes");

// Wave 4 MAX-OUT coverage: themes, query builders, LocalStorageAuthStore, remaining SDK methods.
const cssVars = themeTokensToCSSVars({
  bg: "#fff",
  surface: "#f5f5f5",
  fg: "#111",
  muted: "#666",
  accent: "#0055ff",
  font_display: "serif",
  font_body: "mono",
  radius: "lg",
  header_variant: "minimal",
});
assert.equal(cssVars["--hydro-accent"], "#0055ff");
assert.equal(cssVars["--hydro-radius"], "0.75rem");
const fallbackVars = themeTokensToCSSVars({
  bg: "#000",
  surface: "#111",
  fg: "#fff",
  muted: "#999",
  accent: "#0f0",
  font_display: "unknown",
  font_body: "unknown",
  radius: "unknown",
  header_variant: "split",
});
assert.equal(fallbackVars["--hydro-radius"], "0.5rem");
const styleStr = themeTokensToStyleString({
  bg: "#fff",
  surface: "#f5f5f5",
  fg: "#111",
  muted: "#666",
  accent: "#0055ff",
  font_display: "serif",
  font_body: "mono",
  radius: "lg",
  header_variant: "minimal",
});
assert.ok(styleStr.includes("--hydro-bg: #fff"));

const fakeStorage = new Map();
globalThis.window = {
  localStorage: {
    getItem: (k) => (fakeStorage.has(k) ? fakeStorage.get(k) : null),
    setItem: (k, v) => { fakeStorage.set(k, String(v)); },
    removeItem: (k) => { fakeStorage.delete(k); },
  },
};
const lsAuth = new LocalStorageAuthStore("wave4_auth");
lsAuth.save("ls-tok", { id: "u1" });
assert.equal(lsAuth.token, "ls-tok");
assert.ok(fakeStorage.has("wave4_auth"));
const lsReloaded = new LocalStorageAuthStore("wave4_auth");
assert.equal(lsReloaded.token, "ls-tok");
lsAuth.clear();
assert.equal(fakeStorage.has("wave4_auth"), false);
delete globalThis.window;

const maxCalls = [];
const maxClient = createHydroGoClient({
  origin: "https://max.example.test",
  authStore: new MemoryAuthStore("max-tok"),
  fetch: async (url, init) => {
    maxCalls.push({ url: String(url), method: init?.method || "GET" });
    return new Response(JSON.stringify({ data: [], items: [], devices: [] }), { status: 200 });
  },
});
let changeFired = 0;
const unsubAuth = maxClient.auth.onChange(() => { changeFired++; });
maxClient.auth.clear();
assert.ok(changeFired >= 1);
unsubAuth();

await maxClient.getPage("tr", "hakkimizda");
await maxClient.listPages("tr", 10);
await maxClient.getNews("tr", "duyuru");
await maxClient.push.listDevices("max-tok");
await maxClient.memberRefresh("ref-tok");
await maxClient.memberDevices("max-tok");
await maxClient.approvals.get("ap-1");
await maxClient.dashboards.current();
await maxClient.ledger.createAccount({ code: "100", name: "Cash", type: "asset", currency: "USD" });
await maxClient.ledger.getJournal("j-1");
await maxClient.ledger.getBalance("acc-1");
await maxClient.commerce.getOrder("o-1");
await maxClient.commerce.cancelOrder("o-1", { reason: "customer" });
await maxClient.commerce.refundsRequired();
await maxClient.commerce.countRefundsRequired();
await maxClient.commerce.resolveRefundRequired("r-1", { note: "done" });
await maxClient.commerce.setStock({ variant_id: "v1", available: 10 });
await maxClient.commerce.adjustStock({ variant_id: "v1", delta: -1 });
await maxClient.commerce.listDiscountCodes();
await maxClient.commerce.setDiscountCodeActive("dc-1", { active: true });
await maxClient.commerce.shippingCarriers();
await maxClient.commerce.shipmentOffers("o-1");
await maxClient.commerce.createShipment("o-1", { carrier: "mock" });
await maxClient.commerce.cancelShipment("o-1");
await maxClient.commerce.issueInvoice("o-1");
await maxClient.forms.get("f-1");

const pOpts = pageQueryOptions(maxClient, "tr", "home");
assert.deepEqual(pOpts.queryKey, ["hydrogo", "pages", "tr", "home"]);
await pOpts.queryFn();
const nlOpts = newsListQueryOptions(maxClient, "tr", 5, 0);
assert.deepEqual(nlOpts.queryKey, ["hydrogo", "news", "list", "tr", 5, 0]);
await nlOpts.queryFn();
const niOpts = newsItemQueryOptions(maxClient, "tr", "hello");
assert.deepEqual(niOpts.queryKey, ["hydrogo", "news", "item", "tr", "hello"]);
await niOpts.queryFn();

// Cover realtime WS onerror callback and auth.subscribe wrapper.
let capturedWS = null;
class ErrorMockWS {
  constructor() { capturedWS = this; }
  close() {}
}
const unsubErrWS = maxClient.realtime.subscribe("public:news", () => {}, {
  transport: "ws",
  WebSocketImpl: ErrorMockWS,
});
capturedWS?.onerror?.();
unsubErrWS();

assert.ok(maxCalls.length >= 25, `expected >=25 maxCalls, got ${maxCalls.length}`);
console.log("PASS: Wave 4 max-out client SDK contract (themes, query, LocalStorageAuthStore, all remaining methods)");
