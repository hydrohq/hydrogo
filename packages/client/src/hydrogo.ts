import {
  createMobileAuthService,
  createPushService,
  type MobileLoginInput,
  type PushDeviceRegistrationInput,
} from "./mobile_push.js";
import type { SiteThemesResponse } from "./themes.js";

export type Block = { type: string; payload: Record<string, unknown> };
export type Page = { id: string; locale: string; slug: string; title: string; body: string; blocks: Block[]; status: "draft" | "published"; revision: number; published_revision?: number };
export type PageSummary = { id: string; locale: string; slug: string; title: string; revision: number; publication_generation: number; updated_at: string };
export type NewsItem = { id: string; locale: string; slug: string; title: string; body: string; status: "published"; revision: number; published_revision: number; updated_at: string; created_at?: string; excerpt?: string; cover_media_id?: string; category?: string; author_name?: string; tags?: string; seo_title?: string; seo_description?: string };
export type NewsPage = { data: NewsItem[]; metadata: { limit: number; offset?: number; total?: number; has_more: boolean } };
export type MemberTokenPair = { access_token: string; refresh_token: string; token_type: "Bearer"; expires_in: number; expires_at: string };
export type MemberDevice = { device_id: string; device_name: string; platform: string; created_at: string; last_used_at: string; is_current: boolean };
export type MemberProfile = { id: string; email: string; active: boolean; email_verified_at?: string | null; last_login_at?: string | null; created_at: string; updated_at: string };
export type MemberLoginInput = { email: string; password: string; device_id: string; device_name?: string; platform: string };

export type HydroAPIErrorNested = { code?: string; message?: string; request_id?: string; fields?: Record<string, string> };
export type HydroAPIErrorBody = {
  code?: string;
  message?: string;
  error?: string | HydroAPIErrorNested;
  request_id?: string;
  fields?: Record<string, string>;
};

export class HydroGoError extends Error {
  readonly code: string;
  readonly requestId: string;
  readonly fields: Record<string, string>;
  constructor(readonly status: number, readonly body?: HydroAPIErrorBody, requestId = "") {
    const nested = typeof body?.error === "object" && body.error !== null ? body.error : undefined;
    super(body?.message ?? nested?.message ?? (typeof body?.error === "string" ? body.error : undefined) ?? `HydroGo API returned ${status}`);
    this.name = "HydroGoError";
    this.code = body?.code ?? nested?.code ?? "api_error";
    this.requestId = body?.request_id ?? nested?.request_id ?? requestId;
    this.fields = { ...(body?.fields ?? nested?.fields ?? {}) };
  }
}

// A filter value is an exact match, or {op: value} with op one of eq, ne, gt, gte, lt, lte, in, null, contains.
export type FilterOp = "eq" | "ne" | "gt" | "gte" | "lt" | "lte" | "in" | "null" | "contains";
export type FilterValue = string | Partial<Record<FilterOp, string>>;
// after is the next_cursor of the previous page (keyset paging; use it instead of offset on big lists).
// expand names relation fields whose records come back under "expanded".
export type ContentQuery = {
  limit?: number;
  offset?: number;
  after?: string;
  sort?: string;
  search?: string;
  locale?: string;
  expand?: string[];
  filter?: Record<string, FilterValue>;
  mine?: boolean;
  aggregate?: string;
  metrics?: string;
  group_by?: string;
  date_trunc?: string;
};
export type ContentListMetadata = { limit: number; offset?: number; total?: number; has_more: boolean; locale?: string; next_cursor?: string };
export type ContentList<T> = { data: T[]; metadata: ContentListMetadata };
export type ContentAggregateList<T> = { items: T[]; aggregates: unknown; metadata: ContentListMetadata };
export type Attachment = {
  id: string;
  tenant_id?: string;
  content_type: string;
  record_id: string;
  field_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  visibility: "private";
  created_by?: string;
  created_at: string;
};
export type BatchOperation = { op: "create" | "update" | "delete"; type: string; id?: string; version?: number; fields?: Record<string, unknown> };
export type BatchResult<T = Record<string, unknown>> = { results: T[]; count: number };
export type MemberOrder = { id: string; user_id?: string; status?: string; total?: number; currency?: string; created_at?: string; [key: string]: unknown };
export type AutocompleteSuggestion = { title: string; kind: string; locale: string; slug: string };
export type ContentEvent<T = Record<string, unknown>> = { action: "create" | "update" | "delete"; type: string; record: T };
export type ConnectionState = "connecting" | "connected" | "disconnected" | "reconnecting";
export type CollectionSearchQuery = {
  q: string;
  collections?: string[];
  locale?: string;
  limit?: number;
  offset?: number;
  includeDrafts?: boolean;
  token?: string;
};
export type CollectionSearchHit = {
  collection_id: string;
  record_id: string;
  locale?: string;
  status: string;
  score: number;
  title: string;
  snippet?: string;
  updated_at: string;
};
export type CollectionSearchResponse = {
  data: CollectionSearchHit[];
  metadata: { total: number; limit: number; offset: number };
};
export type RealtimeEvent<T = unknown> = {
  id: string;
  topic: string;
  time: string;
  data?: T;
};
export type RealtimeSubscribeOptions = {
  transport?: "sse" | "ws";
  token?: string;
  lastEventId?: string;
  onStateChange?: (state: ConnectionState) => void;
  minBackoffMs?: number;
  maxBackoffMs?: number;
  maxRetries?: number;
  WebSocketImpl?: new (url: string, protocols?: string | string[]) => WebSocket;
};
export type ContentSubscribeOptions = {
  token?: string;
  onStateChange?: (state: ConnectionState) => void;
  initialLastEventId?: string;
  minBackoffMs?: number;
  maxBackoffMs?: number;
  maxRetries?: number;
};
export type HydroGoRequestOptions = { signal?: AbortSignal; token?: string };
export type ContentGetOptions = HydroGoRequestOptions & { locale?: string; expand?: string[] };
export type ContentMutationOptions = HydroGoRequestOptions & { token?: string; idempotencyKey?: string };

export interface AuthStore {
  token: string;
  model: MemberProfile | null;
  isValid: boolean;
  save(token: string, model: MemberProfile): void;
  clear(): void;
  onChange(callback: (token: string, model: MemberProfile | null) => void): () => void;
}

export class MemoryAuthStore implements AuthStore {
  private _token: string = "";
  private _model: MemberProfile | null = null;
  private readonly listeners: Set<(token: string, model: MemberProfile | null) => void> = new Set();

  constructor(initialToken = "", initialModel: MemberProfile | null = null) {
    this._token = initialToken;
    this._model = initialModel;
  }

  get token(): string {
    return this._token;
  }

  get model(): MemberProfile | null {
    return this._model;
  }

  get isValid(): boolean {
    return Boolean(this._token.trim());
  }

  save(token: string, model: MemberProfile): void {
    this._token = token;
    this._model = model;
    this.notify();
  }

  clear(): void {
    this._token = "";
    this._model = null;
    this.notify();
  }

  onChange(callback: (token: string, model: MemberProfile | null) => void): () => void {
    this.listeners.add(callback);
    return () => {
      this.listeners.delete(callback);
    };
  }

  private notify(): void {
    for (const listener of this.listeners) {
      try {
        listener(this._token, this._model);
      } catch {
        // Ignore listener exceptions
      }
    }
  }
}

export class LocalStorageAuthStore extends MemoryAuthStore {
  private readonly storageKey: string;

  constructor(storageKey = "hydrogo_auth") {
    let initialToken = "";
    let initialModel: MemberProfile | null = null;

    if (typeof window !== "undefined" && typeof window.localStorage !== "undefined") {
      try {
        const raw = window.localStorage.getItem(storageKey);
        if (raw) {
          const parsed = JSON.parse(raw);
          if (parsed && typeof parsed.token === "string") {
            initialToken = parsed.token;
            initialModel = parsed.model ?? null;
          }
        }
      } catch {
        // Ignore parsing or storage access issues
      }
    }

    super(initialToken, initialModel);
    this.storageKey = storageKey;
  }

  override save(token: string, model: MemberProfile): void {
    super.save(token, model);
    if (typeof window !== "undefined" && typeof window.localStorage !== "undefined") {
      try {
        window.localStorage.setItem(this.storageKey, JSON.stringify({ token, model }));
      } catch {
        // Storage quota exceeded or disabled
      }
    }
  }

  override clear(): void {
    super.clear();
    if (typeof window !== "undefined" && typeof window.localStorage !== "undefined") {
      try {
        window.localStorage.removeItem(this.storageKey);
      } catch {
        // Storage disabled
      }
    }
  }
}

export class RecordService<T = Record<string, unknown>> {
  constructor(
    private readonly client: HydroGoClient,
    readonly collectionName: string,
  ) {}

  async list(query?: ContentQuery, options?: HydroGoRequestOptions): Promise<ContentList<T>> {
    return this.client.listContent<T>(this.collectionName, query, options);
  }

  async get(id: string, options?: ContentGetOptions): Promise<T> {
    return this.client.getContent<T>(this.collectionName, id, options, options);
  }

  async create(data: Partial<T>, tokenOrOptions?: string | ContentMutationOptions, options?: HydroGoRequestOptions): Promise<T> {
    return this.client.createContent<T>(this.collectionName, data, tokenOrOptions, options);
  }

  async update(id: string, data: Partial<T>, tokenOrOptions?: string | ContentMutationOptions, options?: HydroGoRequestOptions): Promise<T> {
    return this.client.updateContent<T>(this.collectionName, id, data, tokenOrOptions, options);
  }

  async delete(id: string, tokenOrOptions?: string | ContentMutationOptions, options?: HydroGoRequestOptions): Promise<void> {
    return this.client.deleteContent(this.collectionName, id, tokenOrOptions, options);
  }

  async *iterate(query: ContentQuery = {}, options?: HydroGoRequestOptions): AsyncGenerator<T, void, unknown> {
    let after = query.after;
    while (true) {
      const page = await this.list({ ...query, after }, options);
      for (const item of page.data) {
        yield item;
      }
      if (!page.metadata.has_more || !page.metadata.next_cursor || page.data.length === 0) {
        break;
      }
      after = page.metadata.next_cursor;
    }
  }

  subscribe(
    callback: (event: ContentEvent<T>) => void,
    optionsOrToken?: string | ContentSubscribeOptions,
  ): () => void {
    return this.client.subscribeContent<T>(this.collectionName, callback, optionsOrToken);
  }
}

export type HydroGoClientOptions = {
  origin: string;
  fetch?: typeof fetch;
  timeoutMs?: number;
  signal?: AbortSignal;
  authStore?: AuthStore;
};

const DEFAULT_TIMEOUT_MS = 15_000;
const MAX_TIMEOUT_MS = 120_000;
const MAX_ERROR_BODY_CODEPOINTS = 8_192;
const MAX_RESPONSE_BYTES = 2 * 1024 * 1024;

async function readBoundedResponse(response: Response, maxBytes = MAX_RESPONSE_BYTES): Promise<string> {
  const reader = response.body?.getReader();
  if (!reader) {
    const text = await response.text();
    if (new TextEncoder().encode(text).byteLength > maxBytes) throw new HydroGoError(response.status, { code: "response_too_large", message: "HydroGo API response is too large" }, response.headers.get("x-request-id") ?? "");
    return text;
  }
  const decoder = new TextDecoder();
  let bytes = 0;
  let text = "";
  try {
    while (true) {
      const chunk = await reader.read();
      if (chunk.done) break;
      bytes += chunk.value.byteLength;
      if (bytes > maxBytes) {
        await reader.cancel();
        throw new HydroGoError(response.status, { code: "response_too_large", message: "HydroGo API response is too large" }, response.headers.get("x-request-id") ?? "");
      }
      text += decoder.decode(chunk.value, { stream: true });
    }
    return text + decoder.decode();
  } finally {
    reader.releaseLock();
  }
}

export class HydroGoClient {
  private readonly origin: string;
  private readonly requestFetch: typeof fetch;
  private readonly timeoutMs: number;
  private readonly externalSignal?: AbortSignal;
  readonly authStore: AuthStore;

  constructor(options: string | HydroGoClientOptions) {
    const resolved: HydroGoClientOptions = typeof options === "string" ? { origin: options } : options;
    const rawOrigin = resolved.origin.trim();
    // An empty origin means "same origin as the page" (a relative request) --
    // the common case for a static SPA served from the same domain HydroGo's
    // own API answers on (the usual CGI/static-hosting deployment).
    if (rawOrigin !== "") {
      let parsedOrigin: URL;
      try { parsedOrigin = new URL(rawOrigin); } catch { throw new RangeError("origin must be an absolute HTTP(S) URL, or empty for a same-origin relative request"); }
      if ((parsedOrigin.protocol !== "http:" && parsedOrigin.protocol !== "https:") || parsedOrigin.username || parsedOrigin.password) {
        throw new RangeError("origin must be an absolute HTTP(S) URL without credentials");
      }
    }
    this.origin = rawOrigin.replace(/\/$/, "");
    this.requestFetch = resolved.fetch ?? fetch;
    const timeout = resolved.timeoutMs ?? DEFAULT_TIMEOUT_MS;
    if (!Number.isInteger(timeout) || timeout < 1 || timeout > MAX_TIMEOUT_MS) throw new RangeError("timeoutMs must be between 1 and 120000");
    this.timeoutMs = timeout;
    this.externalSignal = resolved.signal;
    if (resolved.authStore) {
      this.authStore = resolved.authStore;
    } else if (typeof window !== "undefined" && typeof window.localStorage !== "undefined") {
      this.authStore = new LocalStorageAuthStore();
    } else {
      this.authStore = new MemoryAuthStore();
    }
  }

  private mobileService() {
    return createMobileAuthService((path, init, signal) =>
      this.request(path, init, signal ? { signal } : undefined),
    );
  }

  get push() {
    const svc = createPushService((path, init, signal) =>
      this.request(path, init, signal ? { signal } : undefined),
    );
    return {
      registerDevice: (
        accessToken: string,
        input: PushDeviceRegistrationInput,
        options?: HydroGoRequestOptions,
      ) => svc.registerDevice(accessToken, input, options?.signal),
      listDevices: (accessToken: string, options?: HydroGoRequestOptions) =>
        svc.listDevices(accessToken, options?.signal),
      unregisterDevice: (accessToken: string, deviceId: string, options?: HydroGoRequestOptions) =>
        svc.unregisterDevice(accessToken, deviceId, options?.signal),
    };
  }

  get auth() {
    return {
      store: this.authStore,
      get token(): string { return this.store.token; },
      get model(): MemberProfile | null { return this.store.model; },
      get isValid(): boolean { return this.store.isValid; },
      loginMobile: (input: MobileLoginInput, options?: HydroGoRequestOptions) =>
        this.mobileService().loginMobile(input, options?.signal),
      refresh: (refreshToken: string, options?: HydroGoRequestOptions) =>
        this.mobileService().refresh(refreshToken, options?.signal),
      logoutMobile: (accessToken: string, deviceId?: string, options?: HydroGoRequestOptions) =>
        this.mobileService().logoutMobile(accessToken, deviceId, options?.signal),
      loginMember: async (input: MemberLoginInput, options?: HydroGoRequestOptions): Promise<{ tokens: MemberTokenPair; profile: MemberProfile }> => {
        const tokens = await this.memberLogin(input, options);
        const profile = await this.memberMe(tokens.access_token, options);
        this.authStore.save(tokens.access_token, profile);
        return { tokens, profile };
      },
      logout: async (allDevices = false, options?: HydroGoRequestOptions): Promise<void> => {
        const token = this.authStore.token;
        if (token) {
          try {
            await this.memberLogout(token, allDevices, options);
          } finally {
            this.authStore.clear();
          }
        } else {
          this.authStore.clear();
        }
      },
      clear: () => this.authStore.clear(),
      onChange: (callback: (token: string, model: MemberProfile | null) => void) => this.authStore.onChange(callback),
    };
  }

  collection<T = Record<string, unknown>>(name: string): RecordService<T> {
    return new RecordService<T>(this, name);
  }

  get realtime() {
    return {
      subscribe: <T = unknown>(
        channels: string | string[],
        callback: (event: RealtimeEvent<T>) => void,
        options?: RealtimeSubscribeOptions,
      ): (() => void) => this.subscribeRealtime<T>(channels, callback, options),
    };
  }

  async search(query: CollectionSearchQuery, options?: HydroGoRequestOptions): Promise<CollectionSearchResponse> {
    const q = query.q.trim();
    if (!q || q.length > 256) {
      throw new RangeError("search q must contain between 1 and 256 characters");
    }
    const params = new URLSearchParams({ q });
    if (query.collections && query.collections.length > 0) {
      const cleaned = query.collections.map((c) => c.trim()).filter(Boolean);
      if (cleaned.length > 0) params.set("collections", cleaned.join(","));
    }
    if (query.locale?.trim()) params.set("locale", query.locale.trim());
    if (query.limit !== undefined) {
      if (!Number.isInteger(query.limit) || query.limit < 1 || query.limit > 100) {
        throw new RangeError("search limit must be between 1 and 100");
      }
      params.set("limit", String(query.limit));
    }
    if (query.offset !== undefined) {
      if (!Number.isInteger(query.offset) || query.offset < 0 || query.offset > 10000) {
        throw new RangeError("search offset must be between 0 and 10000");
      }
      params.set("offset", String(query.offset));
    }
    if (query.includeDrafts) params.set("include_drafts", "true");

    const effectiveToken = query.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    const headers: Record<string, string> = {};
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;

    const raw = await this.request<{
      data?: CollectionSearchHit[];
      metadata?: { total?: number; limit?: number; offset?: number };
      meta?: { total?: number; limit?: number; offset?: number };
    }>(`/api/v1/search?${params.toString()}`, { headers }, options);

    const meta = raw.metadata ?? raw.meta ?? {};
    const data = Array.isArray(raw.data) ? raw.data : [];
    return {
      data,
      metadata: {
        total: meta.total ?? data.length,
        limit: meta.limit ?? query.limit ?? 20,
        offset: meta.offset ?? query.offset ?? 0,
      },
    };
  }

  async searchAutocomplete(
    q: string,
    locale?: string,
    options?: HydroGoRequestOptions,
  ): Promise<{ items: AutocompleteSuggestion[] }> {
    const term = q.trim();
    if (term.length < 2 || term.length > 80) throw new RangeError("autocomplete q must contain between 2 and 80 characters");
    const params = new URLSearchParams({ q: term });
    if (locale?.trim()) params.set("locale", locale.trim());
    return this.request<{ items: AutocompleteSuggestion[] }>(`/api/v1/search/autocomplete?${params.toString()}`, {}, options);
  }

  private subscribeRealtime<T = unknown>(
    channels: string | string[],
    callback: (event: RealtimeEvent<T>) => void,
    options: RealtimeSubscribeOptions = {},
  ): () => void {
    const channelList = (Array.isArray(channels) ? channels : channels.split(","))
      .map((c) => c.trim())
      .filter(Boolean);
    if (channelList.length === 0 || channelList.length > 16) {
      throw new RangeError("realtime channels must contain between 1 and 16 topics");
    }

    const transport = options.transport ?? "sse";
    const token = options.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    const onStateChange = options.onStateChange;
    const minBackoffMs = options.minBackoffMs ?? 500;
    const maxBackoffMs = options.maxBackoffMs ?? 30_000;
    const maxRetries = options.maxRetries ?? Infinity;

    let aborted = false;
    let lastEventId = options.lastEventId ?? "";
    let retryAttempt = 0;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let activeController: AbortController | null = null;
    let activeSocket: WebSocket | null = null;

    const setState = (state: ConnectionState) => {
      onStateChange?.(state);
    };

    const scheduleReconnect = () => {
      if (aborted || retryAttempt >= maxRetries) {
        setState("disconnected");
        return;
      }
      setState("reconnecting");
      const baseBackoff = Math.min(maxBackoffMs, minBackoffMs * Math.pow(2, retryAttempt));
      const backoff = baseBackoff + Math.random() * Math.min(200, minBackoffMs);
      retryAttempt++;
      reconnectTimer = setTimeout(() => {
        if (!aborted) connect();
      }, backoff);
    };

    const connectSSE = async () => {
      activeController = new AbortController();
      const params = new URLSearchParams({ channels: channelList.join(",") });
      const url = `${this.origin}/api/v1/realtime/events?${params.toString()}`;
      const headers: Record<string, string> = { Accept: "text/event-stream" };
      if (token) headers["Authorization"] = `Bearer ${token}`;
      if (lastEventId) headers["Last-Event-ID"] = lastEventId;

      try {
        const response = await this.requestFetch(url, {
          method: "GET",
          headers,
          signal: activeController.signal,
        });
        if (!response.ok || !response.body) {
          throw new Error(`Realtime SSE failed with status ${response.status}`);
        }
        setState("connected");
        retryAttempt = 0;

        const reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";

        while (!aborted) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const blocks = buffer.split("\n\n");
          buffer = blocks.pop() ?? "";

          for (const block of blocks) {
            let eventData = "";
            for (const line of block.split("\n")) {
              if (line.startsWith("id: ")) {
                lastEventId = line.slice(4).trim();
              } else if (line.startsWith("data: ")) {
                eventData = line.slice(6);
              }
            }
            if (!eventData) continue;
            try {
              const parsed = JSON.parse(eventData) as RealtimeEvent<T>;
              if (parsed.id) lastEventId = parsed.id;
              callback(parsed);
            } catch {
              // Ignore heartbeats or malformed frames
            }
          }
        }
      } catch {
        // Stream failed or aborted
      }

      if (aborted) {
        setState("disconnected");
        return;
      }
      scheduleReconnect();
    };

    const connectWS = () => {
      const WSClass = options.WebSocketImpl ?? (typeof globalThis.WebSocket !== "undefined" ? globalThis.WebSocket : undefined);
      if (!WSClass) {
        throw new Error("WebSocket implementation is unavailable in this runtime");
      }
      const baseOrigin = this.origin || (typeof window !== "undefined" ? window.location.origin : "");
      if (!baseOrigin) {
        throw new RangeError("absolute origin is required for WebSocket realtime subscriptions");
      }
      const wsOrigin = baseOrigin.replace(/^http:/i, "ws:").replace(/^https:/i, "wss:");
      const params = new URLSearchParams({ channels: channelList.join(",") });
      if (lastEventId) params.set("last_event_id", lastEventId);
      const protocols = ["hydrogo.realtime.v1", ...(token ? [`hydrogo.bearer.${token}`] : [])];

      const socket = new WSClass(`${wsOrigin}/api/v1/realtime/ws?${params.toString()}`, protocols);
      activeSocket = socket;

      socket.onopen = () => {
        if (aborted) {
          socket.close();
          return;
        }
        setState("connected");
        retryAttempt = 0;
      };
      socket.onmessage = (msg) => {
        if (typeof msg.data !== "string") return;
        try {
          const parsed = JSON.parse(msg.data) as RealtimeEvent<T>;
          if (parsed.id) lastEventId = parsed.id;
          callback(parsed);
        } catch {
          // Ignore non-JSON frames
        }
      };
      socket.onerror = () => {
        // Closed handler triggers reconnect if needed
      };
      socket.onclose = () => {
        if (activeSocket === socket) activeSocket = null;
        if (aborted) {
          setState("disconnected");
          return;
        }
        scheduleReconnect();
      };
    };

    const connect = () => {
      if (aborted) return;
      setState(retryAttempt === 0 ? "connecting" : "reconnecting");
      if (transport === "ws") {
        connectWS();
      } else {
        void connectSSE();
      }
    };

    connect();

    return () => {
      aborted = true;
      if (reconnectTimer) clearTimeout(reconnectTimer);
      if (activeController) activeController.abort();
      if (activeSocket) {
        try {
          activeSocket.close();
        } catch {
          // Ignore close errors during teardown
        }
      }
      setState("disconnected");
    };
  }

  async getThemes(options?: HydroGoRequestOptions & { themePreview?: string }): Promise<SiteThemesResponse> {
    const suffix = options?.themePreview ? `?theme_preview=${encodeURIComponent(options.themePreview)}` : "";
    return this.getData<SiteThemesResponse>(`/api/v1/site/themes${suffix}`, options);
  }

  async getPage(locale: string, slug: string, options?: HydroGoRequestOptions): Promise<Page> {
    return this.getData<Page>(`/api/v1/pages/by-slug?locale=${encodeURIComponent(locale)}&slug=${encodeURIComponent(slug)}`, options);
  }

  async listPages(locale: string, limit = 20, options?: HydroGoRequestOptions): Promise<PageSummary[]> {
    if (!Number.isInteger(limit) || limit < 1 || limit > 100) throw new RangeError("limit must be between 1 and 100");
    return this.getData<PageSummary[]>(`/api/v1/pages?locale=${encodeURIComponent(locale)}&limit=${limit}`, options);
  }

  async listNews(locale: string, limit = 20, options?: HydroGoRequestOptions): Promise<NewsItem[]> {
    if (!Number.isInteger(limit) || limit < 1 || limit > 100) throw new RangeError("limit must be between 1 and 100");
    return this.getData<NewsItem[]>(`/api/v1/news?locale=${encodeURIComponent(locale)}&limit=${limit}`, options);
  }

  // One page of news with pagination metadata (listNews returns only the items).
  async listNewsPage(locale: string, limit = 20, offset = 0, options?: HydroGoRequestOptions): Promise<NewsPage> {
    if (!Number.isInteger(limit) || limit < 1 || limit > 100) throw new RangeError("limit must be between 1 and 100");
    if (!Number.isInteger(offset) || offset < 0) throw new RangeError("offset must be 0 or greater");
    return this.request<NewsPage>(`/api/v1/news?locale=${encodeURIComponent(locale)}&limit=${limit}&offset=${offset}`, {}, options);
  }

  // URL of an uploaded media file (the id comes from fields such as cover_media_id).
  mediaUrl(id: string): string {
    return `${this.origin}/media/${encodeURIComponent(id)}`;
  }

  async getNews(locale: string, slug: string, options?: HydroGoRequestOptions): Promise<NewsItem> {
    return this.getData<NewsItem>(`/api/v1/news/by-slug?locale=${encodeURIComponent(locale)}&slug=${encodeURIComponent(slug)}`, options);
  }

  // Content types defined in content-types/*.yaml (published records only).
  // The API returns {data, metadata}; list returns it whole so callers can page.
  async listContent<T = Record<string, unknown>>(type: string, query: ContentQuery = {}, options?: HydroGoRequestOptions): Promise<ContentList<T>> {
    const params = new URLSearchParams();
    if (query.limit !== undefined) {
      if (!Number.isInteger(query.limit) || query.limit < 1 || query.limit > 100) throw new RangeError("limit must be between 1 and 100");
      params.set("limit", String(query.limit));
    }
    if (query.offset !== undefined) params.set("offset", String(query.offset));
    if (query.after) params.set("after", query.after);
    if (query.expand?.length) params.set("expand", query.expand.join(","));
    if (query.sort) params.set("sort", query.sort);
    if (query.search) params.set("search", query.search);
    if (query.locale) params.set("locale", query.locale);
    if (query.mine) params.set("mine", "1");
    if (query.aggregate) params.set("aggregate", query.aggregate);
    if (query.metrics) params.set("metrics", query.metrics);
    if (query.group_by) params.set("group_by", query.group_by);
    if (query.date_trunc) params.set("date_trunc", query.date_trunc);
    for (const [field, value] of Object.entries(query.filter ?? {})) {
      if (typeof value === "string") params.set(`filter[${field}]`, value);
      else for (const [op, operand] of Object.entries(value)) if (operand !== undefined) params.set(`filter[${field}][${op}]`, operand);
    }
    const suffix = params.size > 0 ? `?${params}` : "";
    const headers: Record<string, string> = {};
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    return this.request<ContentList<T>>(`/api/v1/content/${encodeURIComponent(type)}${suffix}`, { headers }, options);
  }

  // Runs an aggregate/group_by query. The public API wraps the result as
  // {data: {items, aggregates}, metadata}; this returns the same fields flattened.
  async aggregateContent<T = Record<string, unknown>>(
    type: string,
    query: ContentQuery = {},
    options?: HydroGoRequestOptions,
  ): Promise<ContentAggregateList<T>> {
    const aggregating: ContentQuery = { ...query };
    if (!aggregating.aggregate && !aggregating.metrics) aggregating.aggregate = "count";
    const params = new URLSearchParams();
    if (aggregating.limit !== undefined) {
      if (!Number.isInteger(aggregating.limit) || aggregating.limit < 1 || aggregating.limit > 100) throw new RangeError("limit must be between 1 and 100");
      params.set("limit", String(aggregating.limit));
    }
    if (aggregating.offset !== undefined) params.set("offset", String(aggregating.offset));
    if (aggregating.after) params.set("after", aggregating.after);
    if (aggregating.expand?.length) params.set("expand", aggregating.expand.join(","));
    if (aggregating.sort) params.set("sort", aggregating.sort);
    if (aggregating.search) params.set("search", aggregating.search);
    if (aggregating.locale) params.set("locale", aggregating.locale);
    if (aggregating.mine) params.set("mine", "1");
    if (aggregating.aggregate) params.set("aggregate", aggregating.aggregate);
    if (aggregating.metrics) params.set("metrics", aggregating.metrics);
    if (aggregating.group_by) params.set("group_by", aggregating.group_by);
    if (aggregating.date_trunc) params.set("date_trunc", aggregating.date_trunc);
    for (const [field, value] of Object.entries(aggregating.filter ?? {})) {
      if (typeof value === "string") params.set(`filter[${field}]`, value);
      else for (const [op, operand] of Object.entries(value)) if (operand !== undefined) params.set(`filter[${field}][${op}]`, operand);
    }
    const suffix = params.size > 0 ? `?${params}` : "";
    const headers: Record<string, string> = {};
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    const raw = await this.request<{
      data: { items?: T[]; aggregates?: unknown };
      metadata: ContentListMetadata;
    }>(`/api/v1/content/${encodeURIComponent(type)}${suffix}`, { headers }, options);
    return {
      items: Array.isArray(raw.data?.items) ? raw.data.items : [],
      aggregates: raw.data?.aggregates ?? null,
      metadata: raw.metadata ?? { limit: aggregating.limit ?? 20, has_more: false },
    };
  }

  async getContent<T = Record<string, unknown>>(
    type: string,
    id: string,
    localeOrOptions?: string | ContentGetOptions,
    options?: HydroGoRequestOptions,
  ): Promise<T> {
    const getOpts: ContentGetOptions = typeof localeOrOptions === "string" ? { locale: localeOrOptions, ...options } : { ...localeOrOptions, ...options };
    const params = new URLSearchParams();
    if (getOpts.locale) params.set("locale", getOpts.locale);
    if (getOpts.expand?.length) params.set("expand", getOpts.expand.join(","));
    const suffix = params.size > 0 ? `?${params}` : "";
    const effectiveToken = getOpts.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    return this.getData<T>(`/api/v1/content/${encodeURIComponent(type)}/${encodeURIComponent(id)}${suffix}`, { ...getOpts, token: effectiveToken });
  }

  private idempotencyHeader(tokenOrOptions?: string | ContentMutationOptions): string | undefined {
    if (typeof tokenOrOptions === "string" || tokenOrOptions === undefined) return undefined;
    const key = tokenOrOptions.idempotencyKey;
    if (key !== undefined && !key.trim()) throw new RangeError("idempotencyKey must not be empty");
    return key;
  }

  private resolveMutationArgs(
    tokenOrOptions?: string | ContentMutationOptions,
    options?: HydroGoRequestOptions,
  ): { token?: string; requestOptions?: HydroGoRequestOptions } {
    if (typeof tokenOrOptions === "string") {
      return { token: tokenOrOptions, requestOptions: options };
    }
    const token = tokenOrOptions?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    return { token, requestOptions: tokenOrOptions ?? options };
  }

  async createContent<T = Record<string, unknown>>(
    type: string,
    data: Partial<T>,
    tokenOrOptions?: string | ContentMutationOptions,
    options?: HydroGoRequestOptions,
  ): Promise<T> {
    const { token, requestOptions } = this.resolveMutationArgs(tokenOrOptions, options);
    const effectiveToken = token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    const mutationIdempotency = this.idempotencyHeader(tokenOrOptions);
    if (mutationIdempotency) headers["Idempotency-Key"] = mutationIdempotency;
    const response = await this.request<{ data: T }>(`/api/v1/content/${encodeURIComponent(type)}`, {
      method: "POST",
      headers,
      body: JSON.stringify(data),
    }, requestOptions);
    return response.data;
  }

  async updateContent<T = Record<string, unknown>>(
    type: string,
    id: string,
    data: Partial<T>,
    tokenOrOptions?: string | ContentMutationOptions,
    options?: HydroGoRequestOptions,
  ): Promise<T> {
    const { token, requestOptions } = this.resolveMutationArgs(tokenOrOptions, options);
    const effectiveToken = token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    const mutationIdempotency = this.idempotencyHeader(tokenOrOptions);
    if (mutationIdempotency) headers["Idempotency-Key"] = mutationIdempotency;
    const response = await this.request<{ data: T }>(`/api/v1/content/${encodeURIComponent(type)}/${encodeURIComponent(id)}`, {
      method: "PUT",
      headers,
      body: JSON.stringify(data),
    }, requestOptions);
    return response.data;
  }

  async deleteContent(
    type: string,
    id: string,
    tokenOrOptions?: string | ContentMutationOptions,
    options?: HydroGoRequestOptions,
  ): Promise<void> {
    const { token, requestOptions } = this.resolveMutationArgs(tokenOrOptions, options);
    const effectiveToken = token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    const headers: Record<string, string> = {};
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    const mutationIdempotency = this.idempotencyHeader(tokenOrOptions);
    if (mutationIdempotency) headers["Idempotency-Key"] = mutationIdempotency;
    await this.request<{ data: { id: string } }>(`/api/v1/content/${encodeURIComponent(type)}/${encodeURIComponent(id)}`, {
      method: "DELETE",
      headers,
    }, requestOptions);
  }

  subscribeContent<T = Record<string, unknown>>(
    type: string,
    callback: (event: ContentEvent<T>) => void,
    optionsOrToken?: string | ContentSubscribeOptions,
  ): () => void {
    const opts: ContentSubscribeOptions = typeof optionsOrToken === "string" ? { token: optionsOrToken } : (optionsOrToken ?? {});
    const token = opts.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    const onStateChange = opts.onStateChange;
    const minBackoffMs = opts.minBackoffMs ?? 500;
    const maxBackoffMs = opts.maxBackoffMs ?? 30_000;
    const maxRetries = opts.maxRetries ?? Infinity;

    let aborted = false;
    let activeController: AbortController | null = null;
    let lastEventId = opts.initialLastEventId ?? "";
    let retryAttempt = 0;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;

    const setState = (s: ConnectionState) => {
      onStateChange?.(s);
    };

    const connect = async () => {
      if (aborted) return;
      activeController = new AbortController();
      setState(retryAttempt === 0 ? "connecting" : "reconnecting");

      const url = `${this.origin}/api/v1/content/${encodeURIComponent(type)}/subscribe`;
      const headers: Record<string, string> = { Accept: "text/event-stream" };
      if (token) headers["Authorization"] = `Bearer ${token}`;
      if (lastEventId) headers["Last-Event-ID"] = lastEventId;

      try {
        const response = await this.requestFetch(url, {
          method: "GET",
          headers,
          signal: activeController.signal,
        });

        if (!response.ok || !response.body) {
          throw new Error(`SSE stream failed with status ${response.status}`);
        }

        setState("connected");
        retryAttempt = 0;

        const reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const blocks = buffer.split("\n\n");
          buffer = blocks.pop() ?? "";

          for (const block of blocks) {
            let eventData = "";
            for (const line of block.split("\n")) {
              if (line.startsWith("id: ")) {
                lastEventId = line.slice(4).trim();
              } else if (line.startsWith("data: ")) {
                eventData = line.slice(6);
              }
            }
            if (eventData) {
              try {
                const event = JSON.parse(eventData) as ContentEvent<T>;
                callback(event);
              } catch {
                // Ignore keep-alive or non-JSON payloads
              }
            }
          }
        }
      } catch {
        // Stream aborted or connection ended
      }

      if (aborted) {
        setState("disconnected");
        return;
      }

      if (retryAttempt >= maxRetries) {
        setState("disconnected");
        return;
      }

      setState("reconnecting");
      const baseBackoff = Math.min(maxBackoffMs, minBackoffMs * Math.pow(2, retryAttempt));
      const backoff = baseBackoff + Math.random() * Math.min(200, minBackoffMs);
      retryAttempt++;

      reconnectTimer = setTimeout(() => {
        if (!aborted) {
          connect();
        }
      }, backoff);
    };

    connect();

    return () => {
      aborted = true;
      if (reconnectTimer) clearTimeout(reconnectTimer);
      if (activeController) activeController.abort();
      setState("disconnected");
    };
  }

  async batchContent<T = Record<string, unknown>>(
    operations: BatchOperation[],
    options?: ContentMutationOptions,
  ): Promise<T[]> {
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    if (options?.idempotencyKey) headers["Idempotency-Key"] = options.idempotencyKey;
    // The server wraps the batch as {"data":{"results":[...],"count":N},"metadata":null}.
    const response = await this.request<{ data: BatchResult<T> }>("/api/v1/content/batch", {
      method: "POST",
      headers,
      body: JSON.stringify({ operations }),
    }, options);
    return response.data?.results ?? [];
  }

  async batchTypeContent<T = Record<string, unknown>>(
    type: string,
    operations: BatchOperation[],
    options?: ContentMutationOptions,
  ): Promise<T[]> {
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    if (options?.idempotencyKey) headers["Idempotency-Key"] = options.idempotencyKey;
    const response = await this.request<{ data: BatchResult<T> }>(`/api/v1/content/${encodeURIComponent(type)}/batch`, {
      method: "POST",
      headers,
      body: JSON.stringify({ operations }),
    }, options);
    return response.data?.results ?? [];
  }

  async listAttachments<T = Attachment>(type: string, id: string, options?: HydroGoRequestOptions): Promise<{ items: T[] }> {
    const headers: Record<string, string> = {};
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    // The server answers {"data":[...],"metadata":null}; there is no total field.
    const response = await this.request<{ data: T[] }>(
      `/api/v1/content/${encodeURIComponent(type)}/${encodeURIComponent(id)}/attachments`,
      { headers },
      options,
    );
    return { items: response.data ?? [] };
  }

  async uploadAttachment(
    type: string,
    id: string,
    fieldId: string,
    file: Blob,
    filename?: string,
    options?: HydroGoRequestOptions,
  ): Promise<Attachment> {
    const form = new FormData();
    form.set("field_id", fieldId);
    if (filename) form.set("file", file, filename);
    else form.set("file", file);
    const headers: Record<string, string> = {};
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    const response = await this.request<{ data: Attachment }>(
      `/api/v1/content/${encodeURIComponent(type)}/${encodeURIComponent(id)}/attachments`,
      { method: "POST", headers, body: form },
      options,
    );
    return response.data;
  }

  async downloadAttachment(type: string, id: string, attachmentId: string, options?: HydroGoRequestOptions): Promise<Response> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    const headers: Record<string, string> = {};
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    try {
      const response = await this.requestFetch(
        `${this.origin}/api/v1/content/${encodeURIComponent(type)}/${encodeURIComponent(id)}/attachments/${encodeURIComponent(attachmentId)}`,
        { headers, signal: options?.signal ?? controller.signal },
      );
      if (!response.ok) {
        const raw = [...(await readBoundedResponse(response))].slice(0, MAX_ERROR_BODY_CODEPOINTS).join("");
        let body: HydroAPIErrorBody | undefined;
        try { body = JSON.parse(raw) as HydroAPIErrorBody; } catch { /* keep body absent */ }
        throw new HydroGoError(response.status, body, response.headers.get("x-request-id") ?? "");
      }
      return response;
    } finally {
      clearTimeout(timer);
    }
  }

  async deleteAttachment(type: string, id: string, attachmentId: string, options?: ContentMutationOptions): Promise<void> {
    const headers: Record<string, string> = {};
    const effectiveToken = options?.token ?? (this.authStore.isValid ? this.authStore.token : undefined);
    if (effectiveToken) headers["Authorization"] = `Bearer ${effectiveToken}`;
    if (options?.idempotencyKey) headers["Idempotency-Key"] = options.idempotencyKey;
    await this.request<void>(
      `/api/v1/content/${encodeURIComponent(type)}/${encodeURIComponent(id)}/attachments/${encodeURIComponent(attachmentId)}`,
      { method: "DELETE", headers },
      options,
    );
  }

  // Member methods use only the explicit bearer passed by the host application.
  // They never opt into browser cookies, so a consumer client cannot silently
  // cross the browser-session/staff boundary.
  async memberLogin(input: MemberLoginInput, options?: HydroGoRequestOptions): Promise<MemberTokenPair> {
    return this.request<MemberTokenPair>("/api/v1/mobile/member/auth/login", { method: "POST", credentials: "omit", headers: { "Content-Type": "application/json" }, body: JSON.stringify(input) }, options);
  }

  async memberRegister(input: MemberLoginInput, options?: HydroGoRequestOptions): Promise<MemberTokenPair> {
    return this.request<MemberTokenPair>("/api/v1/mobile/member/auth/register", { method: "POST", credentials: "omit", headers: { "Content-Type": "application/json" }, body: JSON.stringify(input) }, options);
  }

  async memberRefresh(refreshToken: string, options?: HydroGoRequestOptions): Promise<MemberTokenPair> {
    if (!refreshToken.trim()) throw new RangeError("refreshToken is required");
    return this.request<MemberTokenPair>("/api/v1/mobile/member/auth/refresh", { method: "POST", credentials: "omit", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ refresh_token: refreshToken }) }, options);
  }

  async memberLogout(accessToken: string, allDevices = false, options?: HydroGoRequestOptions): Promise<void> {
    const path = allDevices ? "/api/v1/mobile/member/auth/revoke-all" : "/api/v1/mobile/member/auth/revoke";
    await this.request<void>(path, { method: "POST", credentials: "omit", headers: this.memberHeaders(accessToken) }, options);
  }

  async memberDevices(accessToken: string, options?: HydroGoRequestOptions): Promise<MemberDevice[]> {
    const response = await this.request<{ devices: MemberDevice[] }>("/api/v1/mobile/member/auth/devices", { credentials: "omit", headers: this.memberHeaders(accessToken) }, options);
    return response.devices;
  }

  async memberMe(accessToken: string, options?: HydroGoRequestOptions): Promise<MemberProfile> {
    return this.request<MemberProfile>("/api/v1/mobile/member/me", { credentials: "omit", headers: this.memberHeaders(accessToken) }, options);
  }

  async memberOrders(accessToken: string, limit = 100, options?: HydroGoRequestOptions): Promise<{ orders: MemberOrder[]; limit: number }> {
    if (!Number.isInteger(limit) || limit < 1 || limit > 100) throw new RangeError("limit must be between 1 and 100");
    return this.request<{ orders: MemberOrder[]; limit: number }>(
      `/api/v1/mobile/member/orders?limit=${limit}`,
      { credentials: "omit", headers: this.memberHeaders(accessToken) },
      options,
    );
  }

  async memberOrder(accessToken: string, orderId: string, options?: HydroGoRequestOptions): Promise<MemberOrder> {
    if (!orderId.trim()) throw new RangeError("orderId is required");
    return this.request<MemberOrder>(
      `/api/v1/mobile/member/orders/${encodeURIComponent(orderId)}`,
      { credentials: "omit", headers: this.memberHeaders(accessToken) },
      options,
    );
  }

  async listMobileDevices(accessToken: string, options?: HydroGoRequestOptions): Promise<MemberDevice[]> {
    const response = await this.request<{ devices: MemberDevice[] }>(
      "/api/v1/mobile/auth/devices",
      { credentials: "omit", headers: this.memberHeaders(accessToken) },
      options,
    );
    return response.devices;
  }

  async revokeMobileDevice(accessToken: string, deviceId: string, options?: HydroGoRequestOptions): Promise<void> {
    if (!deviceId.trim()) throw new RangeError("deviceId is required");
    await this.request<void>(
      "/api/v1/mobile/auth/revoke",
      {
        method: "POST",
        credentials: "omit",
        headers: { ...this.memberHeaders(accessToken), "Content-Type": "application/json" },
        body: JSON.stringify({ device_id: deviceId }),
      },
      options,
    );
  }

  async revokeAllMobileDevices(accessToken: string, options?: HydroGoRequestOptions): Promise<void> {
    await this.request<void>(
      "/api/v1/mobile/auth/revoke-all",
      { method: "POST", credentials: "omit", headers: this.memberHeaders(accessToken) },
      options,
    );
  }

  private adminRequest<T>(
    method: string,
    path: string,
    body?: unknown,
    options?: HydroGoRequestOptions & { idempotencyKey?: string },
  ): Promise<T> {
    const headers: Record<string, string> = {};
    if (options?.token) headers["Authorization"] = `Bearer ${options.token}`;
    if (options?.idempotencyKey) headers["Idempotency-Key"] = options.idempotencyKey;
    if (body !== undefined) headers["Content-Type"] = "application/json";
    return this.request<T>(path, {
      method,
      headers,
      ...(body !== undefined ? { body: JSON.stringify(body) } : {}),
    }, options);
  }

  get approvals() {
    const req = this.adminRequest.bind(this);
    return {
      list: (query: Record<string, string | number | undefined> = {}, options?: HydroGoRequestOptions) => {
        const params = new URLSearchParams();
        for (const [k, v] of Object.entries(query)) if (v !== undefined) params.set(k, String(v));
        return req<{ data: unknown }>("GET", `/api/v1/admin/approvals${params.size ? `?${params}` : ""}`, undefined, options);
      },
      get: (id: string, options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", `/api/v1/admin/approvals/${encodeURIComponent(id)}`, undefined, options),
      approve: (id: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/approvals/${encodeURIComponent(id)}/approve`, body, options),
      reject: (id: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/approvals/${encodeURIComponent(id)}/reject`, body, options),
    };
  }

  get dashboards() {
    const req = this.adminRequest.bind(this);
    return {
      list: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/dashboards", undefined, options),
      get: (id: string, options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", `/api/v1/admin/dashboards/${encodeURIComponent(id)}`, undefined, options),
      current: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/dashboard", undefined, options),
    };
  }

  get ledger() {
    const req = this.adminRequest.bind(this);
    return {
      listAccounts: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/ledger/accounts", undefined, options),
      createAccount: (body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", "/api/v1/admin/ledger/accounts", body, options),
      postJournal: (body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", "/api/v1/admin/ledger/journals", body, options),
      getJournal: (id: string, options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", `/api/v1/admin/ledger/journals/${encodeURIComponent(id)}`, undefined, options),
      reverseJournal: (id: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/ledger/journals/${encodeURIComponent(id)}/reverse`, body, options),
      getBalance: (accountId: string, options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", `/api/v1/admin/ledger/accounts/${encodeURIComponent(accountId)}/balance`, undefined, options),
      getStatement: (accountId: string, query: Record<string, string | number | undefined> = {}, options?: HydroGoRequestOptions) => {
        const params = new URLSearchParams();
        for (const [k, v] of Object.entries(query)) if (v !== undefined) params.set(k, String(v));
        return req<{ data: unknown }>("GET", `/api/v1/admin/ledger/accounts/${encodeURIComponent(accountId)}/statement${params.size ? `?${params}` : ""}`, undefined, options);
      },
      reconcile: (query: { account_id: string; date?: string }, options?: HydroGoRequestOptions) => {
        const params = new URLSearchParams({ account_id: query.account_id });
        if (query.date) params.set("date", query.date);
        return req<{ data: unknown }>("GET", `/api/v1/admin/ledger/reconcile?${params}`, undefined, options);
      },
      trialBalance: (query: { as_of?: string; currency?: string } = {}, options?: HydroGoRequestOptions) => {
        const params = new URLSearchParams();
        if (query.as_of) params.set("as_of", query.as_of);
        if (query.currency) params.set("currency", query.currency);
        return req<{ data: unknown }>("GET", `/api/v1/admin/ledger/reports/trial-balance${params.size ? `?${params}` : ""}`, undefined, options);
      },
      aging: (query: { kind?: "ar" | "ap" | string; as_of?: string; currency?: string } = {}, options?: HydroGoRequestOptions) => {
        const params = new URLSearchParams();
        if (query.kind) params.set("kind", query.kind);
        if (query.as_of) params.set("as_of", query.as_of);
        if (query.currency) params.set("currency", query.currency);
        return req<{ data: unknown }>("GET", `/api/v1/admin/ledger/reports/aging${params.size ? `?${params}` : ""}`, undefined, options);
      },
    };
  }

  get commerce() {
    const req = this.adminRequest.bind(this);
    return {
      listOrders: (query: Record<string, string | number | undefined> = {}, options?: HydroGoRequestOptions) => {
        const params = new URLSearchParams();
        for (const [k, v] of Object.entries(query)) if (v !== undefined) params.set(k, String(v));
        return req<{ data: unknown }>("GET", `/api/v1/admin/commerce/orders${params.size ? `?${params}` : ""}`, undefined, options);
      },
      getOrder: (id: string, options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", `/api/v1/admin/commerce/orders/${encodeURIComponent(id)}`, undefined, options),
      refundOrder: (id: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/orders/${encodeURIComponent(id)}/refund`, body, options),
      cancelOrder: (id: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/orders/${encodeURIComponent(id)}/cancel`, body, options),
      refundsRequired: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/commerce/refunds-required", undefined, options),
      countRefundsRequired: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/commerce/refunds-required/count", undefined, options),
      resolveRefundRequired: (id: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/refunds-required/${encodeURIComponent(id)}/resolve`, body, options),
      listStock: (variantIdsOrOptions?: string[] | HydroGoRequestOptions, options?: HydroGoRequestOptions) => {
        const isIds = Array.isArray(variantIdsOrOptions);
        const ids = isIds ? variantIdsOrOptions.filter(Boolean) : [];
        const suffix = ids.length ? `?variant_ids=${encodeURIComponent(ids.join(","))}` : "";
        return req<{ data: unknown }>("GET", `/api/v1/admin/commerce/stock${suffix}`, undefined, isIds ? options : variantIdsOrOptions);
      },
      setStock: (body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) => req<{ data: unknown }>("POST", "/api/v1/admin/commerce/stock", body, options),
      adjustStock: (body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) => req<{ data: unknown }>("POST", "/api/v1/admin/commerce/stock/adjust", body, options),
      lowStock: (queryOrOptions?: { threshold?: number } | HydroGoRequestOptions, options?: HydroGoRequestOptions) => {
        const hasQuery = queryOrOptions && "threshold" in queryOrOptions;
        const suffix = hasQuery && queryOrOptions.threshold !== undefined ? `?threshold=${encodeURIComponent(String(queryOrOptions.threshold))}` : "";
        return req<{ data: unknown }>("GET", `/api/v1/admin/commerce/stock/low${suffix}`, undefined, hasQuery ? options : (queryOrOptions as HydroGoRequestOptions | undefined));
      },
      stockMovements: (variantId: string, queryOrOptions?: { limit?: number; offset?: number } | HydroGoRequestOptions, options?: HydroGoRequestOptions) => {
        const isQuery = queryOrOptions && ("limit" in queryOrOptions || "offset" in queryOrOptions);
        const params = new URLSearchParams();
        if (isQuery) {
          if (queryOrOptions.limit !== undefined) params.set("limit", String(queryOrOptions.limit));
          if (queryOrOptions.offset !== undefined) params.set("offset", String(queryOrOptions.offset));
        }
        const suffix = params.size ? `?${params}` : "";
        return req<{ data: unknown }>("GET", `/api/v1/admin/commerce/stock/${encodeURIComponent(variantId)}/movements${suffix}`, undefined, isQuery ? options : (queryOrOptions as HydroGoRequestOptions | undefined));
      },
      listDiscountCodes: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/commerce/discount-codes", undefined, options),
      createDiscountCode: (body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) => req<{ data: unknown }>("POST", "/api/v1/admin/commerce/discount-codes", body, options),
      setDiscountCodeActive: (id: string, body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/discount-codes/${encodeURIComponent(id)}/active`, body, options),
      shippingCarriers: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/commerce/shipping/carriers", undefined, options),
      invoicingStatus: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/commerce/invoicing/status", undefined, options),
      shipmentOffers: (orderId: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/orders/${encodeURIComponent(orderId)}/shipment/offers`, body, options),
      createShipment: (orderId: string, body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/orders/${encodeURIComponent(orderId)}/shipment`, body, options),
      cancelShipment: (orderId: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/orders/${encodeURIComponent(orderId)}/shipment/cancel`, body, options),
      issueInvoice: (orderId: string, body: Record<string, unknown> = {}, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("POST", `/api/v1/admin/commerce/orders/${encodeURIComponent(orderId)}/invoice`, body, options),
    };
  }

  get forms() {
    const req = this.adminRequest.bind(this);
    return {
      list: (options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", "/api/v1/admin/site/forms", undefined, options),
      get: (id: string, options?: HydroGoRequestOptions) => req<{ data: unknown }>("GET", `/api/v1/admin/site/forms/${encodeURIComponent(id)}`, undefined, options),
      create: (body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) => req<{ data: unknown }>("POST", "/api/v1/admin/site/forms", body, options),
      update: (id: string, body: Record<string, unknown>, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<{ data: unknown }>("PUT", `/api/v1/admin/site/forms/${encodeURIComponent(id)}`, body, options),
      delete: (id: string, options?: HydroGoRequestOptions & { idempotencyKey?: string }) =>
        req<void>("DELETE", `/api/v1/admin/site/forms/${encodeURIComponent(id)}`, undefined, options),
    };
  }

  // Public content endpoints wrap their payload as {data, metadata}.
  private async getData<T>(path: string, options?: HydroGoRequestOptions): Promise<T> {
    const response = await this.request<{ data: T }>(path, {}, options);
    return response.data;
  }

  private memberHeaders(accessToken: string): Record<string, string> {
    if (!accessToken.trim()) throw new RangeError("accessToken is required");
    return { Authorization: `Bearer ${accessToken}` };
  }

  private async request<T>(path: string, init: RequestInit = {}, options?: HydroGoRequestOptions): Promise<T> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    const externalSignal = options?.signal ?? init.signal ?? this.externalSignal;
    const forwardAbort = () => controller.abort(externalSignal?.reason);
    if (externalSignal) {
      if (externalSignal.aborted) forwardAbort();
      else externalSignal.addEventListener("abort", forwardAbort, { once: true });
    }
    try {
      const mergedInit: RequestInit = { ...init, signal: controller.signal };
      if (options?.token) {
        const requestHeaders = new Headers(init.headers);
        if (!requestHeaders.has("Authorization")) requestHeaders.set("Authorization", `Bearer ${options.token}`);
        mergedInit.headers = requestHeaders;
      }
      const response = await this.requestFetch(`${this.origin}${path}`, mergedInit);
      const declaredLength = Number(response.headers.get("content-length") || 0);
      if (declaredLength > 2 * 1024 * 1024) {
        throw new HydroGoError(response.status, { code: "response_too_large", message: "HydroGo API response is too large" }, response.headers.get("x-request-id") ?? "");
      }
      if (response.status === 204) return undefined as T;
      if (!response.ok) {
        const raw = [...(await readBoundedResponse(response))].slice(0, MAX_ERROR_BODY_CODEPOINTS).join("");
        let body: HydroAPIErrorBody | undefined;
        try { body = JSON.parse(raw) as HydroAPIErrorBody; } catch { /* keep body absent */ }
        throw new HydroGoError(response.status, body, response.headers.get("x-request-id") ?? "");
      }
      const raw = await readBoundedResponse(response);
      return JSON.parse(raw) as T;
    } finally {
      clearTimeout(timer);
      externalSignal?.removeEventListener("abort", forwardAbort);
    }
  }
}

export function createHydroGoClient(options: string | HydroGoClientOptions): HydroGoClient { return new HydroGoClient(options); }
