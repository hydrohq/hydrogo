import type { Collection, Field } from '$lib/api/types';
import { t } from '$lib/i18n/index.svelte';
import { humanizeOptionLabel } from './aggregateQuery';

export type FilterOp = 'eq' | 'ne' | 'gt' | 'gte' | 'lt' | 'lte' | 'in' | 'contains' | 'null';

export interface FilterRule {
  field: string;
  op: FilterOp;
  value: string;
}

export interface SavedViewConfig {
  filters?: FilterRule[];
  sort?: string;
  columns?: string[];
  status?: string;
}

export interface SavedView {
  id: string;
  collection_id: string;
  owner_actor?: string;
  is_owner: boolean;
  name: string;
  shared: boolean;
  config: SavedViewConfig;
  created_at: string;
  updated_at: string;
}

export function fieldKeyOf(f: Field): string {
  return f.id || f.name || '';
}

/** Returns readable, filterable fields eligible for compound filters. */
export function readableFilterableFields(
  collection: Collection | undefined,
  canRead: (perm?: string) => boolean,
  hiddenFieldId?: string | null
): Field[] {
  if (!collection?.fields) return [];
  return collection.fields.filter((f) => {
    const k = fieldKeyOf(f);
    if (!k || k === hiddenFieldId || !f.filterable || f.private) return false;
    if (f.read_permission && !canRead(f.read_permission)) return false;
    return f.kind !== 'richtext' && f.kind !== 'media' && f.kind !== 'attachment' && f.kind !== 'lines';
  });
}

/** Returns readable fields eligible for list table column toggles. */
export function readableListableFields(
  collection: Collection | undefined,
  canRead: (perm?: string) => boolean,
  hiddenFieldId?: string | null
): Field[] {
  if (!collection?.fields) return [];
  return collection.fields.filter((f) => {
    const k = fieldKeyOf(f);
    if (!k || k === hiddenFieldId || f.private) return false;
    if (f.read_permission && !canRead(f.read_permission)) return false;
    return true;
  });
}

/** Lists supported backend filter operators for a given field kind. */
export function operatorsForField(field: Field | undefined): FilterOp[] {
  if (!field) return ['eq', 'ne'];
  switch (field.kind) {
    case 'number':
    case 'date':
    case 'datetime':
      return ['eq', 'ne', 'gt', 'gte', 'lt', 'lte', 'null'];
    case 'text':
    case 'textarea':
      return ['contains', 'eq', 'ne', 'in', 'null'];
    case 'select':
      return ['eq', 'ne', 'in', 'contains', 'null'];
    case 'boolean':
      return ['eq', 'ne', 'null'];
    case 'relation':
      return field.relation?.many ? ['in'] : ['eq', 'ne', 'in', 'null'];
    default:
      return ['eq', 'ne', 'null'];
  }
}

export function filterOpLabel(op: FilterOp): string {
  switch (op) {
    case 'eq':
      return t('schema.filters.op.eq');
    case 'ne':
      return t('schema.filters.op.ne');
    case 'gt':
      return t('schema.filters.op.gt');
    case 'gte':
      return t('schema.filters.op.gte');
    case 'lt':
      return t('schema.filters.op.lt');
    case 'lte':
      return t('schema.filters.op.lte');
    case 'in':
      return t('schema.filters.op.in');
    case 'contains':
      return t('schema.filters.op.contains');
    case 'null':
      return t('schema.filters.op.null');
  }
}

export function filterOpSymbol(op: FilterOp): string {
  switch (op) {
    case 'eq':
      return '=';
    case 'ne':
      return '≠';
    case 'gt':
      return '>';
    case 'gte':
      return '≥';
    case 'lt':
      return '<';
    case 'lte':
      return '≤';
    case 'in':
      return '∈';
    case 'contains':
      return '~';
    case 'null':
      return '?';
  }
}

/** Appends compound filter rules into URL query params (`filter[f]` / `filter[f][op]`). */
export function applyFilterRules(
  params: Record<string, string | number>,
  rules: FilterRule[] | undefined
): void {
  if (!rules || rules.length === 0) return;
  for (const rule of rules) {
    const field = rule.field.trim();
    const val = rule.value.trim();
    if (!field || val === '') continue;
    const key = rule.op === 'eq' ? `filter[${field}]` : `filter[${field}][${rule.op}]`;
    params[key] = val;
  }
}

/** Builds clean query parameters for collection list and aggregate endpoints. */
export function buildSharedFilterParams(opts: {
  search?: string;
  hasServerSearch?: boolean;
  statusFilter?: string;
  hasStatus?: boolean;
  fieldFilters?: Record<string, string>;
  filterRules?: FilterRule[];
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
  applyFilterRules(params, opts.filterRules);
  return params;
}

/** Formats a compact human-readable chip label for a compound filter rule. */
export function formatFilterRuleChip(rule: FilterRule, field: Field | undefined): string {
  const fieldLabel = field?.label || rule.field;
  if (rule.op === 'null') {
    const isEmpty = rule.value === 'true';
    return `${fieldLabel}: ${isEmpty ? t('schema.filters.isEmpty') : t('schema.filters.isSet')}`;
  }
  let displayValue = rule.value;
  if (field?.kind === 'boolean') {
    displayValue = rule.value === 'true' ? t('common.yes') : t('common.no');
  } else if (field?.kind === 'select') {
    if (rule.op === 'in') {
      displayValue = rule.value
        .split(',')
        .map((v) => humanizeOptionLabel(v.trim(), field.options))
        .join(', ');
    } else {
      displayValue = humanizeOptionLabel(rule.value, field.options);
    }
  }
  return `${fieldLabel} ${filterOpSymbol(rule.op)} ${displayValue}`;
}

/** Maps a boolean/select field into dropdown options for legacy non-content collections. */
export function legacyFilterOptions(f: Field): { value: string; label: string }[] {
  if (f.kind === 'boolean') {
    return [
      { value: 'true', label: t('common.yes') },
      { value: 'false', label: t('common.no') },
    ];
  }
  return (f.options || []).map((opt) => ({
    value: typeof opt === 'string' ? opt : String(opt.value),
    label: typeof opt === 'string' ? humanizeOptionLabel(opt) : opt.label,
  }));
}

/** Whether the current actor may share saved views for a collection. */
export function canShareCollectionViews(
  collection: Collection | undefined,
  hasPermission: (perm: string) => boolean
): boolean {
  if (!collection) return false;
  if (collection.source === 'content_type') {
    return collection.write_permission
      ? hasPermission(collection.write_permission)
      : hasPermission('admin.content.write');
  }
  return hasPermission('admin.content.write');
}

/** Resolves visible list columns from saved keys, falling back to default columns. */
export function resolveListColumns(
  allListable: Field[],
  keys: string[] | null,
  fallback: Field[]
): Field[] {
  if (!keys || keys.length === 0) return fallback;
  const byKey = new Map(allListable.map((f) => [fieldKeyOf(f), f]));
  const picked = keys.map((k) => byKey.get(k)).filter((f): f is Field => Boolean(f));
  return picked.length > 0 ? picked : fallback;
}
