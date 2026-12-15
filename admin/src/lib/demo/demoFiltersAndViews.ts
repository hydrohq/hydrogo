import type { SavedView } from '$lib/schema/filterRules';
import type { DemoState } from './seedData';

export interface DemoViewHelpers {
  save: (state: DemoState) => void;
  audit: (state: DemoState, action: string, target: string, method: string) => void;
  newId: (prefix: string) => string;
}

const RESERVED_PARAMS = new Set([
  'limit',
  'offset',
  'sort',
  'search',
  'q',
  'after',
  'expand',
  'locale',
  'status',
  'metrics',
  'group_by',
  'date_trunc',
  'sum',
]);

function compareScalars(actual: unknown, expected: string): number | null {
  const numA = Number(actual);
  const numB = Number(expected);
  if (actual !== null && actual !== '' && expected.trim() !== '' && Number.isFinite(numA) && Number.isFinite(numB)) {
    return numA - numB;
  }
  const strA = String(actual ?? '');
  return strA.localeCompare(expected);
}

function matchCondition(rawVal: unknown, op: string, expected: string): boolean {
  switch (op) {
    case 'contains':
      return String(rawVal ?? '').toLowerCase().includes(expected.toLowerCase());
    case 'ne': {
      if (rawVal === null || rawVal === undefined || rawVal === '') return true;
      const cmp = compareScalars(rawVal, expected);
      return cmp !== 0;
    }
    case 'gt': {
      if (rawVal === null || rawVal === undefined || rawVal === '') return false;
      const cmp = compareScalars(rawVal, expected);
      return cmp !== null && cmp > 0;
    }
    case 'gte': {
      if (rawVal === null || rawVal === undefined || rawVal === '') return false;
      const cmp = compareScalars(rawVal, expected);
      return cmp !== null && cmp >= 0;
    }
    case 'lt': {
      if (rawVal === null || rawVal === undefined || rawVal === '') return false;
      const cmp = compareScalars(rawVal, expected);
      return cmp !== null && cmp < 0;
    }
    case 'lte': {
      if (rawVal === null || rawVal === undefined || rawVal === '') return false;
      const cmp = compareScalars(rawVal, expected);
      return cmp !== null && cmp <= 0;
    }
    case 'in': {
      const set = new Set(expected.split(',').map((s) => s.trim()));
      return set.has(String(rawVal ?? ''));
    }
    case 'null': {
      const wantNull = expected.trim().toLowerCase() === 'true';
      const isNull = rawVal === null || rawVal === undefined || rawVal === '';
      return wantNull ? isNull : !isNull;
    }
    case 'eq':
    default: {
      if (expected === '') return true;
      const cmp = compareScalars(rawVal, expected);
      return cmp === 0;
    }
  }
}

/** Filters and optionally sorts demo records matching HydroGo list query params. */
export function filterDemoRecords(
  items: Array<Record<string, any>>,
  params: URLSearchParams,
): Array<Record<string, any>> {
  const status = (params.get('status') || '').trim();
  const q = (params.get('search') || params.get('q') || '').trim().toLowerCase();

  const filtered = items.filter((item) => {
    if (status && String(item.status ?? '') !== status) return false;
    for (const [k, val] of params.entries()) {
      if (val === '' && !k.endsWith('[null]')) continue;
      const mOp = /^filter\[([^\]]+)\]\[([^\]]+)\]$/.exec(k);
      if (mOp) {
        if (!matchCondition(item[mOp[1]], mOp[2], val)) return false;
        continue;
      }
      const mEq = /^filter\[([^\]]+)\]$/.exec(k);
      if (mEq) {
        if (!matchCondition(item[mEq[1]], 'eq', val)) return false;
        continue;
      }
      if (!RESERVED_PARAMS.has(k) && !k.startsWith('filter[') && k in item) {
        if (!matchCondition(item[k], 'eq', val)) return false;
      }
    }
    if (q) {
      const haystack = JSON.stringify(item).toLowerCase();
      if (!haystack.includes(q)) return false;
    }
    return true;
  });

  const sortRaw = (params.get('sort') || '').trim();
  if (!sortRaw) return filtered;
  const desc = sortRaw.startsWith('-');
  const sortField = desc || sortRaw.startsWith('+') ? sortRaw.slice(1) : sortRaw;
  return [...filtered].sort((a, b) => {
    const numA = Number(a[sortField]);
    const numB = Number(b[sortField]);
    let cmp: number;
    if (a[sortField] != null && b[sortField] != null && Number.isFinite(numA) && Number.isFinite(numB)) {
      cmp = numA - numB;
    } else {
      cmp = String(a[sortField] ?? '').localeCompare(String(b[sortField] ?? ''));
    }
    return desc ? -cmp : cmp;
  });
}

function parseCents(raw: unknown): number | null {
  if (raw === null || raw === undefined || raw === '') return null;
  const n = Number(raw);
  return Number.isFinite(n) ? Math.round(n * 100) : null;
}

function formatCents(cents: number): string {
  return (cents / 100).toFixed(2);
}

/** Computes exact-decimal aggregates over filtered demo records. */
export function computeDemoAggregate(
  records: Array<Record<string, any>>,
  params: URLSearchParams,
): { total: Record<string, any>; groups?: Array<Record<string, any>> } {
  const filtered = filterDemoRecords(records, params);
  const metricsRaw = (params.get('metrics') || 'count')
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
  const groupBy = params.get('group_by') || '';
  const dateTrunc = params.get('date_trunc') || '';

  const summarize = (rows: Array<Record<string, any>>) => {
    const out: Record<string, any> = {
      count: rows.length,
      sums: {} as Record<string, string>,
      avgs: {} as Record<string, string>,
      mins: {} as Record<string, string>,
      maxs: {} as Record<string, string>,
    };
    for (const metric of metricsRaw) {
      const [kind, field] = metric.split(':');
      if (!field) continue;
      const vals = rows.map((r) => parseCents(r[field])).filter((v): v is number => v !== null);
      if (kind === 'sum') {
        out.sums[field] = formatCents(vals.reduce((acc, v) => acc + v, 0));
      } else if (kind === 'avg' && vals.length > 0) {
        out.avgs[field] = formatCents(Math.round(vals.reduce((acc, v) => acc + v, 0) / vals.length));
      } else if (kind === 'min' && vals.length > 0) {
        out.mins[field] = formatCents(Math.min(...vals));
      } else if (kind === 'max' && vals.length > 0) {
        out.maxs[field] = formatCents(Math.max(...vals));
      }
    }
    return out;
  };

  const total = summarize(filtered);
  if (!groupBy) return { total };

  const buckets = new Map<string, Array<Record<string, any>>>();
  for (const row of filtered) {
    let key = String(row[groupBy] ?? '—');
    if (dateTrunc === 'day' && key.length >= 10) {
      key = key.slice(0, 10);
    }
    const list = buckets.get(key) ?? [];
    list.push(row);
    buckets.set(key, list);
  }

  const groups = Array.from(buckets.entries())
    .sort((a, b) => a[0].localeCompare(b[0]))
    .map(([key, rows]) => ({ key, ...summarize(rows) }));

  return { total, groups };
}

/** Handles tab badge counts in demo mode. */
export function computeDemoViewCounts(state: DemoState, typeId: string): { tabs: Array<{ id: string; count: number }> } {
  const col = state.schema.resources.find((r) => r.id === typeId);
  const rows = state.content[typeId] ?? [];
  const tabs = (col?.views?.tabs ?? []).map((tab) => {
    const tabParams = new URLSearchParams(tab.resolved_filter || tab.filter || '');
    return {
      id: tab.id,
      count: filterDemoRecords(rows, tabParams).length,
    };
  });
  return { tabs };
}

/** Handles Saved Views CRUD in demo mode persisted in localStorage. */
export function handleDemoSavedViews(
  state: DemoState,
  typeId: string,
  viewId: string | undefined,
  method: string,
  payload: any,
  h: DemoViewHelpers,
): { status?: number; response: unknown } {
  if (!state.savedViews) state.savedViews = {};
  const list = (state.savedViews[typeId] ??= []);

  if (method === 'GET' && !viewId) {
    return { response: { data: list } };
  }

  if (method === 'POST' && !viewId) {
    const now = new Date().toISOString();
    const created: SavedView = {
      id: h.newId('sv'),
      collection_id: typeId,
      owner_actor: state.user.email,
      is_owner: true,
      name: String(payload?.name || 'Saved View').trim() || 'Saved View',
      shared: Boolean(payload?.shared),
      config: payload?.config ?? {},
      created_at: now,
      updated_at: now,
    };
    list.push(created);
    h.audit(state, `${typeId}.saved_view.create`, created.id, 'POST');
    h.save(state);
    return { response: { data: created } };
  }

  if (method === 'PATCH' && viewId) {
    const idx = list.findIndex((v) => v.id === viewId);
    if (idx === -1) {
      const err: Error & { status?: number } = new Error('saved view not found');
      err.status = 404;
      throw err;
    }
    const existing = list[idx];
    const updated: SavedView = {
      ...existing,
      name: payload?.name ? String(payload.name).trim() : existing.name,
      shared: typeof payload?.shared === 'boolean' ? payload.shared : existing.shared,
      config: payload?.config ?? existing.config,
      updated_at: new Date().toISOString(),
    };
    list[idx] = updated;
    h.audit(state, `${typeId}.saved_view.update`, viewId, 'PATCH');
    h.save(state);
    return { response: { data: updated } };
  }

  if (method === 'DELETE' && viewId) {
    state.savedViews[typeId] = list.filter((v) => v.id !== viewId);
    h.audit(state, `${typeId}.saved_view.delete`, viewId, 'DELETE');
    h.save(state);
    return { response: { ok: true } };
  }

  return { response: { data: list } };
}
