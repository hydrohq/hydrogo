import type { Collection, Field, SelectOption } from '$lib/api/types';
import { t } from '$lib/i18n/index.svelte';
import { statusLabel } from '$lib/i18n/labels';
import { applyTabFilter } from './views';

export interface AggregateGroupItem {
  key?: string | number | boolean;
  keys?: Record<string, string | number | boolean>;
  count: number;
  sums?: Record<string, string>;
  avgs?: Record<string, string>;
  mins?: Record<string, string>;
  maxs?: Record<string, string>;
}

export interface AggregatePayload {
  total?: AggregateGroupItem;
  groups?: AggregateGroupItem[];
}

export type CalcMetric = '' | 'count' | 'sum' | 'avg' | 'min' | 'max';

export function fieldKey(f: Field): string {
  return f.id || f.name || '';
}

/** Builds clean query parameters matching GenericListView's active filters. */
export function buildAggregateFilterParams(opts: {
  search?: string;
  hasServerSearch?: boolean;
  statusFilter?: string;
  hasStatus?: boolean;
  fieldFilters?: Record<string, string>;
  tabFilter?: string | null;
}): Record<string, string | number> {
  const params: Record<string, string | number> = {};
  if (opts.hasServerSearch && opts.search?.trim()) {
    params.search = opts.search.trim();
  }
  if (opts.hasStatus && opts.statusFilter) {
    params.status = opts.statusFilter;
  }
  if (opts.fieldFilters) {
    for (const [k, v] of Object.entries(opts.fieldFilters)) {
      if (v !== '') params[`filter[${k}]`] = v;
    }
  }
  applyTabFilter(params, opts.tabFilter);
  return params;
}

/**
 * Picks the primary readable non-private numeric field for KPI sum/avg cards.
 * Prefers visible list columns before falling back to other collection fields.
 */
export function pickKpiNumericField(
  collection: Collection,
  listFields: Field[],
  canRead: (perm?: string) => boolean
): Field | null {
  const isCandidate = (f: Field) =>
    f.kind === 'number' && !f.private && (!f.read_permission || canRead(f.read_permission));
  return listFields.find(isCandidate) ?? (collection.fields ?? []).find(isCandidate) ?? null;
}

/**
 * Picks a filterable single-value field safe for /aggregate?group_by=.
 * Prefers collection.state_machine.field when marked filterable, then select/boolean fields.
 */
export function pickKpiGroupField(
  collection: Collection,
  canRead: (perm?: string) => boolean
): Field | null {
  const fields = collection.fields ?? [];
  const isGroupable = (f: Field) => {
    const fWithMany = f as Field & { many?: boolean };
    return (
      Boolean(f.filterable) &&
      !f.private &&
      !fWithMany.many &&
      (!f.read_permission || canRead(f.read_permission)) &&
      (f.kind === 'select' || f.kind === 'boolean' || f.kind === 'text')
    );
  };
  const smFieldId = collection.state_machine?.field;
  if (smFieldId) {
    const smField = fields.find((f) => fieldKey(f) === smFieldId);
    if (smField && isGroupable(smField)) return smField;
  }
  return (
    fields.find((f) => isGroupable(f) && f.kind === 'select') ??
    fields.find((f) => isGroupable(f) && f.kind === 'boolean') ??
    null
  );
}

/** Formats a select option / status token into a crisp human-readable label. */
export function humanizeOptionLabel(value: string, options?: (SelectOption | string)[]): string {
  if (!value) return '—';
  if (options) {
    for (const opt of options) {
      if (typeof opt !== 'string' && String(opt.value) === value && opt.label) {
        return opt.label;
      }
    }
  }
  const localized = statusLabel(value);
  if (localized !== value) return localized;
  const spaced = value.replace(/_/g, ' ');
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

/** Formats a group key using select option labels or boolean labels cleanly. */
export function formatAggregateGroupLabel(field: Field, rawKey: unknown): string {
  if (rawKey === null || rawKey === undefined || rawKey === '') return '—';
  const text = String(rawKey);
  if (field.kind === 'boolean') {
    if (text === 'true') return t('common.yes');
    if (text === 'false') return t('common.no');
  }
  if (field.kind === 'select') {
    return humanizeOptionLabel(text, field.options);
  }
  return statusLabel(text);
}
