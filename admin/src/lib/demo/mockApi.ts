import { createInitialDemoState, buildDashboardPayload, type DemoState } from './seedData';
import { handleErpDemoRequest } from './erpMockHandlers';
import { filterDemoRecords } from './demoFiltersAndViews';

const STORAGE_KEY = 'hydrogo_admin_demo_v7';

function loadState(): DemoState {
  if (typeof window === 'undefined') return createInitialDemoState();
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as DemoState;
      if (parsed && parsed.schema && parsed.user) {
        return parsed;
      }
    }
  } catch {
    // Fallback to fresh seed if localStorage is corrupted
  }
  const fresh = createInitialDemoState();
  saveState(fresh);
  return fresh;
}

function saveState(state: DemoState): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
  } catch {
    // Ignore quota errors in private browsing
  }
}

export function resetDemoState(): void {
  const fresh = createInitialDemoState();
  saveState(fresh);
  if (typeof window !== 'undefined') {
    window.location.reload();
  }
}

function parseBody(body: BodyInit | null | undefined): any {
  if (!body) return {};
  if (typeof body === 'string') {
    try {
      return JSON.parse(body);
    } catch {
      const params = new URLSearchParams(body);
      return Object.fromEntries(params.entries());
    }
  }
  return {};
}

function newId(prefix: string): string {
  return `${prefix}_${Math.random().toString(36).slice(2, 10)}`;
}

function recordAudit(state: DemoState, action: string, target: string, method: string): void {
  state.audit.unshift({
    id: newId('aud'),
    at: new Date().toISOString(),
    action,
    resource: action.split('.')[0] || 'system',
    actor: state.user.email,
    target,
    request_id: newId('req'),
    after_json: JSON.stringify({ ip: '127.0.0.1', method, email: state.user.email }),
  });
  if (state.audit.length > 50) state.audit.length = 50;
}

function filterRecords(items: Array<Record<string, any>>, params: URLSearchParams): Array<Record<string, any>> {
  return filterDemoRecords(items, params);
}

function crudList(
  items: Array<Record<string, any>>,
  method: string,
  subId: string | undefined,
  payload: any,
  state: DemoState,
  prefix: string,
  entityName: string,
  params?: URLSearchParams,
): any {
  if (method === 'GET') {
    if (subId) {
      const found = items.find((item) => item.id === subId || item.slug === subId);
      if (!found) {
        const err: any = new Error(`${entityName} not found`);
        err.status = 404;
        throw err;
      }
      return { data: found };
    }
    const filtered = params ? filterRecords(items, params) : items;
    const limit = Number(params?.get('limit') || 0);
    const offset = Number(params?.get('offset') || 0);
    const slice = limit > 0 ? filtered.slice(offset, offset + limit) : filtered;
    const hasMore = limit > 0 && offset + slice.length < filtered.length;
    return {
      data: slice,
      items: slice,
      total: filtered.length,
      metadata: { total: filtered.length, limit: limit || filtered.length, offset, has_more: hasMore },
    };
  }

  if (method === 'POST' && !subId) {
    const now = new Date().toISOString();
    const created = {
      id: newId(prefix),
      status: 'draft',
      created_at: now,
      updated_at: now,
      ...payload,
    };
    items.unshift(created);
    recordAudit(state, `${entityName}.create`, created.id, 'POST');
    saveState(state);
    return { data: created };
  }

  if ((method === 'PUT' || method === 'PATCH') && subId) {
    const idx = items.findIndex((item) => item.id === subId);
    if (idx === -1) {
      const err: any = new Error(`${entityName} not found`);
      err.status = 404;
      throw err;
    }
    items[idx] = { ...items[idx], ...payload, updated_at: new Date().toISOString() };
    recordAudit(state, `${entityName}.update`, subId, method);
    saveState(state);
    return { data: items[idx] };
  }

  if (method === 'DELETE' && subId) {
    const idx = items.findIndex((item) => item.id === subId);
    if (idx !== -1) {
      items.splice(idx, 1);
      recordAudit(state, `${entityName}.delete`, subId, 'DELETE');
      saveState(state);
    }
    return { ok: true };
  }

  return { data: items, total: items.length };
}

export async function handleDemoRequest<T>(
  endpoint: string,
  options: {
    method?: string;
    body?: BodyInit | null;
    noAuthRedirect?: boolean;
    params?: Record<string, string | number | boolean | undefined>;
  } = {}
): Promise<T> {
  const method = (options.method || 'GET').toUpperCase();
  const [rawPath, rawQuery = ''] = endpoint.split('?');
  const path = rawPath.replace(/\/+$/, '') || '/';
  const params = new URLSearchParams(rawQuery);
  if (options.params) {
    for (const [key, value] of Object.entries(options.params)) {
      if (value !== undefined) {
        params.append(key, String(value));
      }
    }
  }
  const state = loadState();
  const payload = parseBody(options.body);

  // Auth endpoints
  if (path === '/auth/login' && method === 'POST') {
    state.authenticated = true;
    recordAudit(state, 'auth.login', 'session', 'POST');
    saveState(state);
    return { ok: true, data: { user: state.user } } as T;
  }
  if (path === '/auth/logout' && method === 'POST') {
    state.authenticated = false;
    saveState(state);
    return { ok: true } as T;
  }

  if (!state.authenticated && path === '/api/v1/admin/me') {
    const err: any = new Error('Unauthorized');
    err.status = 401;
    err.code = 'UNAUTHORIZED';
    throw err;
  }

  if (path === '/api/v1/admin/me') {
    return {
      data: {
        user: state.user,
        permissions: ['*'],
        locale: state.site?.account_locale ?? null,
        csrf_token: 'hyd_demo_csrf_token',
      },
    } as T;
  }

  if (path === '/api/v1/admin/account/locale' && method === 'PUT') {
    state.site.account_locale = payload?.locale || null;
    saveState(state);
    return { data: { locale: state.site.account_locale } } as T;
  }

  if (path === '/api/v1/admin/schema') {
    return { data: state.schema } as T;
  }

  if (path === '/api/v1/admin/dashboard') {
    return { data: buildDashboardPayload(state) } as T;
  }

  if (path === '/api/v1/admin/dashboard/recent') {
    const recent = [
      ...state.pages.map((p) => ({ ...p, kind: 'page' })),
      ...state.news.map((n) => ({ ...n, kind: 'news' })),
    ].slice(0, 10);
    return { data: recent, items: recent, total: recent.length } as T;
  }

  if (path === '/api/v1/admin/audit') {
    return {
      data: state.audit,
      items: state.audit,
      total: state.audit.length,
      metadata: { total: state.audit.length, limit: 25, offset: 0 },
    } as T;
  }

  if (path === '/api/v1/admin/notifications') {
    return { data: state.notifications, items: state.notifications, unread: state.notifications.filter((n) => !n.read).length } as T;
  }
  if (path === '/api/v1/admin/notifications/read-all' && method === 'POST') {
    state.notifications.forEach((n) => { n.read = true; });
    saveState(state);
    return { ok: true } as T;
  }

  if (path === '/api/v1/admin/roles') {
    return {
      data: [
        { id: 'admin', name: 'Administrator', permissions: ['*'] },
        { id: 'editor', name: 'Editor', permissions: ['content:read', 'content:write', 'media:write'] },
        { id: 'viewer', name: 'Viewer', permissions: ['content:read', 'audit:read'] },
      ],
    } as T;
  }

  if (path.endsWith('/presence') || path.endsWith('/presence/leave')) {
    return { data: [] } as T;
  }

  if (path === '/api/v1/admin/pages/blocks') {
    return {
      data: {
        types: [
          { type: 'hero', label: 'Hero', badge: 'Hero', payload_mode: 'fields' },
          { type: 'cta', label: 'Call to action', badge: 'CTA', payload_mode: 'fields' },
          { type: 'faq', label: 'FAQ', badge: 'FAQ', payload_mode: 'items' },
          { type: 'pricing_table', label: 'Pricing table', badge: 'Pricing', payload_mode: 'items' },
          { type: 'testimonials', label: 'Testimonials', badge: 'Testimonials', payload_mode: 'items' },
          { type: 'carousel', label: 'Image carousel', badge: 'Carousel', payload_mode: 'json' },
          { type: 'columns', label: 'Columns', badge: 'Columns', payload_mode: 'json' },
          { type: 'feature_list', label: 'Feature list', badge: 'Features', payload_mode: 'json' },
          { type: 'stats', label: 'Statistics', badge: 'Stats', payload_mode: 'json' },
          { type: 'trust_bar', label: 'Trust badges', badge: 'Trust', payload_mode: 'json' },
          { type: 'callout', label: 'Callout', badge: 'Callout', payload_mode: 'json' },
          { type: 'contact_cta', label: 'Call / WhatsApp contact', badge: 'Contact', payload_mode: 'json' },
        ],
      },
    } as T;
  }

  if (path.startsWith('/api/v1/admin/pages')) {
    const subId = path.split('/')[5];
    return crudList(state.pages, method, subId, payload, state, 'pg', 'pages') as T;
  }

  if (path.startsWith('/api/v1/admin/news')) {
    const parts = path.split('/');
    const subId = parts[5];
    const action = parts[6];
    if (subId === 'categories' || subId === 'tags') {
      return { data: [] } as T;
    }
    if (method === 'POST' && subId && (action === 'publish' || action === 'retract' || action === 'schedule')) {
      const idx = state.news.findIndex((item) => item.id === subId);
      if (idx !== -1) {
        const nextStatus = action === 'publish' ? 'published' : action === 'retract' ? 'retracted' : 'scheduled';
        state.news[idx] = {
          ...state.news[idx],
          status: nextStatus,
          ...(action === 'schedule' && payload?.scheduled_at ? { scheduled_at: payload.scheduled_at } : {}),
          updated_at: new Date().toISOString(),
        };
        recordAudit(state, `news.${action}`, subId, 'POST');
        saveState(state);
        return { data: state.news[idx] } as T;
      }
    }
    return crudList(state.news, method, subId, payload, state, 'nw', 'news') as T;
  }

  const erpHandled = handleErpDemoRequest(state, path, method, params, payload, {
    save: saveState,
    audit: recordAudit,
    newId,
  });
  if (erpHandled.handled) {
    return erpHandled.response as T;
  }

  if (path === '/api/v1/admin/favorites' || path.startsWith('/api/v1/admin/favorites/')) {
    const store = state as unknown as Record<string, any>;
    if (!Array.isArray(store.favorites)) store.favorites = [];
    const favId = path.split('/')[5];
    if (method === 'GET') {
      return { data: store.favorites, metadata: { total: store.favorites.length } } as T;
    }
    if (method === 'POST') {
      const existing = store.favorites.find((f: any) => f.path === payload?.path);
      if (existing) {
        existing.label = payload?.label || existing.label;
        saveState(state);
        return { data: existing } as T;
      }
      const created = { id: newId('fav'), ...payload, position: store.favorites.length, created_at: new Date().toISOString() };
      store.favorites.push(created);
      saveState(state);
      return { data: created } as T;
    }
    if (method === 'DELETE' && favId) {
      store.favorites = store.favorites.filter((f: any) => f.id !== favId);
      saveState(state);
      return { ok: true } as T;
    }
  }

  if (path.startsWith('/api/v1/admin/content-trash/')) {
    const store = state as unknown as Record<string, any>;
    if (!store.trash || typeof store.trash !== 'object') store.trash = {};
    const parts = path.split('/');
    const typeId = parts[5];
    const recId = parts[6];
    const action = parts[7];
    if (!Array.isArray(store.trash[typeId])) store.trash[typeId] = [];
    if (method === 'GET' && !recId) {
      return { data: store.trash[typeId], metadata: { total: store.trash[typeId].length } } as T;
    }
    if (method === 'POST' && recId && action === 'restore') {
      const idx = store.trash[typeId].findIndex((r: any) => String(r.id) === recId);
      if (idx === -1) { const err: any = new Error('not found'); err.status = 404; throw err; }
      const entry = store.trash[typeId].splice(idx, 1)[0];
      if (!state.content[typeId]) state.content[typeId] = [];
      state.content[typeId].unshift(entry.snapshot);
      saveState(state);
      return { data: entry.snapshot } as T;
    }
    if (method === 'DELETE' && recId) {
      store.trash[typeId] = store.trash[typeId].filter((r: any) => String(r.id) !== recId);
      saveState(state);
      return { ok: true } as T;
    }
  }

  if (path === '/api/v1/admin/comms/inbound' && method === 'POST') {
    return { data: { matched: [], count: 0 } } as T;
  }

  if (path.startsWith('/api/v1/admin/content/')) {
    const parts = path.split('/');
    const typeId = parts[5];
    const subId = parts[6];
    if (!state.content[typeId]) state.content[typeId] = [];
    if (method === 'DELETE' && subId) {
      const store = state as unknown as Record<string, any>;
      if (!store.trash || typeof store.trash !== 'object') store.trash = {};
      if (!Array.isArray(store.trash[typeId])) store.trash[typeId] = [];
      const row = state.content[typeId].find((item) => String(item.id) === subId);
      if (row) {
        store.trash[typeId].unshift({
          id: String(row.id),
          collection_id: typeId,
          label: String(row.name || row.title || row.invoice_no || row.full_name || row.id),
          version: Number(row.version || 1),
          created_at: String(row.created_at || new Date().toISOString()),
          deleted_at: new Date().toISOString(),
          deleted_by: state.user?.email || 'admin',
          snapshot: row,
        });
      }
    }
    if (method === 'PATCH' && subId && payload && typeof payload.fields === 'object' && payload.fields !== null) {
      const rows = state.content[typeId];
      const idx = rows.findIndex((item) => String(item.id) === subId);
      if (idx === -1) {
        const err: any = new Error(`${typeId} not found`);
        err.status = 404;
        throw err;
      }
      const next = { ...rows[idx] };
      for (const [k, v] of Object.entries(payload.fields as Record<string, unknown>)) {
        if (v === null || v === '') delete next[k];
        else next[k] = v;
      }
      next.version = (typeof next.version === 'number' ? next.version : 1) + 1;
      next.updated_at = new Date().toISOString();
      rows[idx] = next;
      recordAudit(state, `${typeId}.patch`, subId, 'PATCH');
      saveState(state);
      return { data: next } as T;
    }
    return crudList(state.content[typeId], method, subId, payload, state, typeId.slice(0, 3), typeId, params) as T;
  }

  if (path.startsWith('/api/v1/admin/users')) {
    const subId = path.split('/')[5];
    return crudList(state.users, method, subId, payload, state, 'usr', 'users') as T;
  }

  if (path.startsWith('/api/v1/admin/members')) {
    const parts = path.split('/');
    const subId = parts[5];
    const action = parts[6];
    if (method === 'POST' && subId && action === 'verify') {
      const m = state.members.find((item) => item.id === subId);
      if (m) {
        m.email_verified_at = new Date().toISOString();
        m.email_verified = true;
        saveState(state);
      }
      return { ok: true, data: m } as T;
    }
    if (method === 'POST' && !subId) {
      payload.email_verified_at = payload.email_verified ? new Date().toISOString() : null;
    }
    return crudList(state.members, method, subId, payload, state, 'mem', 'members') as T;
  }

  if (path.startsWith('/api/v1/admin/media')) {
    const subId = path.split('/')[5];
    return crudList(state.media, method, subId, payload, state, 'med', 'media') as T;
  }

  if (path.startsWith('/api/v1/admin/site')) {
    const section = path.split('/')[5] || 'general';
    if (section === 'settings') {
      if (!Array.isArray(state.site.settings)) {
        state.site.settings = [];
      }
      if ((method === 'PUT' || method === 'POST' || method === 'PATCH') && Array.isArray(payload?.settings)) {
        const map = new Map<string, string>(
          (state.site.settings as Array<{ key: string; value: string }>).map((item) => [item.key, item.value])
        );
        for (const item of payload.settings) {
          if (item && typeof item.key === 'string') {
            map.set(item.key, String(item.value ?? ''));
          }
        }
        state.site.settings = Array.from(map.entries()).map(([key, value]) => ({ key, value }));
        recordAudit(state, 'site.settings.update', 'settings', method);
        saveState(state);
      }
      return { data: state.site.settings } as T;
    }
    if (method === 'PUT' || method === 'POST' || method === 'PATCH') {
      state.site[section] = { ...(state.site[section] || {}), ...payload };
      recordAudit(state, `site.${section}.update`, section, method);
      saveState(state);
    }
    return { data: state.site[section] || {} } as T;
  }

  if (path.startsWith('/api/v1/admin/system/updates/policy')) {
    const policy = state.autoUpdatePolicy ?? {
      channel: 'off',
      window_start_hour: 3,
      window_end_hour: 5,
      env_locked: false,
      last_outcome: 'applied',
      last_applied_version: '0.23.0',
    };
    if (method === 'POST' || method === 'PUT') {
      const next = {
        ...policy,
        channel: payload?.channel === 'patch' || payload?.channel === 'minor' ? payload.channel : 'off',
        window_start_hour: typeof payload?.window_start_hour === 'number' ? payload.window_start_hour : policy.window_start_hour,
        window_end_hour: typeof payload?.window_end_hour === 'number' ? payload.window_end_hour : policy.window_end_hour,
      };
      state.autoUpdatePolicy = next;
      recordAudit(state, 'system.updates.policy', 'auto_update_policy', method);
      saveState(state);
      return { data: next } as T;
    }
    return { data: policy } as T;
  }

  if (path.startsWith('/api/v1/admin/system/updates')) {
    return {
      data: {
        current_version: '0.23.0',
        latest_version: '0.23.0',
        update_available: false,
        edition: 'core',
        runtime_mode: 'standalone',
        can_self_update: true,
        auto_update_allowed: false,
        change_type: 'none',
        notes: '### HydroGo v0.23.0\n- Semantic CRM/ERP field formats (`email`, `phone`, `url`, `currency`, `percent`, `rating`) with validation, OpenAPI formats, import examples, and smart cell/form rendering\n- Spreadsheet inline table editing (`PATCH /api/v1/admin/content/{type}/{id}`) with double-click/`Enter`/`F2` edit, keyboard navigation, sticky first column, and drag-resizable columns\n- Collection soft-delete Trash (`/api/v1/admin/content-trash/{type}`), restore with original IDs/sequences, and confirmed permanent purge\n- Personal sidebar `Favorites` (`/api/v1/admin/favorites`) for pinning collections, saved views, and records\n- Lightweight inbound comms ingest (`POST /api/v1/admin/comms/inbound`) merged with outbound outbox entries in the record timeline',
        checked_at: new Date().toISOString(),
      },
    } as T;
  }

  if (path.startsWith('/api/v1/admin/system/telemetry')) {
    const cur = state.telemetryState ?? { state: 'enabled', enabled: true, env_locked: false };
    const preview_payload = {
      install_id: 'demo-00000000-0000-4000-8000-000000000001',
      version: '0.23.0',
      edition: 'core',
      os: 'linux',
      arch: 'arm64',
      runtime: 'standalone',
      dialect: 'sqlite',
      mem_bucket: '64-128MB',
      req_bucket: '10k-100k',
      err5xx_bucket: '0',
    };
    if (method === 'POST') {
      const enabled = Boolean(payload?.enabled);
      const deletedPast = !enabled && Boolean(payload?.delete_past);
      const next = {
        state: (enabled ? 'enabled' : 'disabled') as 'enabled' | 'disabled',
        enabled,
        env_locked: false,
        deleted_past: deletedPast,
      };
      state.telemetryState = next;
      recordAudit(state, 'system.telemetry.update', 'telemetry', method);
      saveState(state);
      return { data: { ...next, endpoint: 'https://updates.hydrogo.dev/telemetry/ping', preview_payload } } as T;
    }
    return { data: { ...cur, endpoint: 'https://updates.hydrogo.dev/telemetry/ping', preview_payload } } as T;
  }

  if (path.startsWith('/api/v1/admin/system/health')) {
    return { data: { ok: true, status: 'healthy', database: 'ok', checked_at: new Date().toISOString() } } as T;
  }

  if (path.startsWith('/api/v1/admin/system/metrics')) {
    return {
      data: {
        Uptime: 172_800_000_000_000,
        Requests: 28450,
        InFlight: 2,
        Views: 18920,
        Errors: 1,
        Errors4xx: 1,
        Errors5xx: 0,
        AvgLatencyMS: 3.8,
        UniqueVisitors: 612,
        Goroutines: 24,
        CPUCount: 2,
        GOMAXPROCS: 2,
        HeapAllocBytes: 42 * 1024 * 1024,
        HeapInUseBytes: 58 * 1024 * 1024,
        HeapSysBytes: 96 * 1024 * 1024,
        HeapObjects: 184210,
        HasDatabase: true,
        Database: { MaxOpenConnections: 1, OpenConnections: 1, InUseConnections: 0, IdleConnections: 1, WaitCount: 0, WaitDuration: 0 },
        Cache: { Hits: 18420, Misses: 124, Loads: 124, LoadErrors: 0, Evictions: 0, Expirations: 14 },
        Jobs: { Depth: 0, Leased: 0, DeadLettered: 0 },
        TopPaths: [
          { Path: '/api/v1/content/pages', Requests: 14210, Views: 14210, Errors: 0, AvgMS: 0.42, P50MS: 0.35, P95MS: 0.85, P99MS: 1.4, Status2xx: 14210, Status3xx: 0, Status4xx: 0, Status5xx: 0 },
          { Path: '/api/v1/news', Requests: 8940, Views: 4710, Errors: 0, AvgMS: 0.58, P50MS: 0.45, P95MS: 1.1, P99MS: 2.0, Status2xx: 8940, Status3xx: 0, Status4xx: 0, Status5xx: 0 },
        ],
      },
    } as T;
  }

  if (path === '/api/v1/admin/commerce/marketing/meta') {
    const base = {
      available: true,
      enabled: true,
      pixel_id: '123456789012345',
      has_access_token: true,
      access_token_hint: '••••demo',
      test_event_code: 'TEST12345',
      catalog_feed_url: 'https://demo.hydrogo.dev/feeds/meta-catalog.xml',
      google_feed_url: 'https://demo.hydrogo.dev/google-shopping.xml',
      outbox_pending: 0,
    };
    if (method === 'PUT') {
      return { data: { ...base, ...(payload as Record<string, unknown>) } } as T;
    }
    return { data: base } as T;
  }

  if (path === '/api/v1/admin/commerce/marketing/meta/test' && method === 'POST') {
    return { data: { events_received: 1, fbtrace_id: 'DEMO-TRACE-01' } } as T;
  }

  if (path === '/api/v1/admin/system/services') {
    return { data: { services: [] } } as T;
  }

  if (path.startsWith('/api/v1/admin/system')) {
    return {
      data: {
        version: '0.23.0',
        go_version: 'go1.27.5',
        dialect: 'sqlite',
        capacity_profile: 'standard',
        dev_mode: false,
        safe_mode: false,
        modules: state.schema.modules,
        driver: 'browser-localstorage-demo',
        status: 'healthy',
        uptime_seconds: 172800,
      },
    } as T;
  }

  if (method === 'GET') {
    return { data: [], items: [], total: 0 } as T;
  }
  return { ok: true, data: payload } as T;
}
