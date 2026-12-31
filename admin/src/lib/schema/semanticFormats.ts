import type { Collection, ContentItem, Field } from '$lib/api/types';
import { formatExactDecimal } from '$lib/formatExactDecimal';

export const MAX_RATING = 5;

export function fieldKeyOf(f: Field): string {
  return f.id || f.name || '';
}

export function isSafeExternalUrl(raw: unknown): raw is string {
  if (typeof raw !== 'string') return false;
  const trimmed = raw.trim();
  if (!trimmed || /\s/.test(trimmed)) return false;
  try {
    const parsed = new URL(trimmed);
    return (parsed.protocol === 'http:' || parsed.protocol === 'https:') && Boolean(parsed.host);
  } catch {
    return false;
  }
}

export function displayUrlLabel(raw: string): string {
  try {
    const parsed = new URL(raw);
    const path = parsed.pathname === '/' ? '' : parsed.pathname;
    const text = `${parsed.host}${path}`;
    return text.length > 36 ? `${text.slice(0, 35)}…` : text;
  } catch {
    return raw;
  }
}

export function resolveCurrencyCode(field: Field, item: Record<string, unknown>): string {
  if (field.currency_field) {
    const dynamic = item[field.currency_field];
    if (typeof dynamic === 'string' && dynamic.trim()) {
      return dynamic.trim().toUpperCase();
    }
  }
  return field.currency?.trim().toUpperCase() ?? '';
}

export function formatCurrencyCell(field: Field, item: Record<string, unknown>, raw: unknown): string {
  if (raw === null || raw === undefined || raw === '') return '—';
  const num = formatExactDecimal(String(raw), {
    decimals: (field as Field & { decimals?: number }).decimals ?? 2,
  });
  const code = resolveCurrencyCode(field, item);
  return code ? `${num} ${code}` : num;
}

export function formatPercentCell(field: Field, raw: unknown): string {
  if (raw === null || raw === undefined || raw === '') return '—';
  const num = formatExactDecimal(String(raw), {
    decimals: (field as Field & { decimals?: number }).decimals,
  });
  return `${num}%`;
}

export function clampRating(raw: unknown): number {
  const n = Number(raw);
  if (!Number.isFinite(n)) return 0;
  return Math.max(0, Math.min(MAX_RATING, Math.round(n)));
}

export function isServerManagedField(collection: Collection | undefined, field: Field): boolean {
  const key = fieldKeyOf(field);
  if (!key) return true;
  if (field.read_only) return true;
  if (collection?.state_machine?.field && collection.state_machine.field === key) return true;
  if (
    collection?.fields?.some(
      (other) =>
        (other.kind === 'lines' || other.widget === 'lines') &&
        (other.rollup_field === key ||
          other.net_rollup_field === key ||
          other.tax_rollup_field === key ||
          other.withholding_rollup_field === key)
    )
  ) {
    return true;
  }
  return false;
}

export function canInlineEditField(
  collection: Collection | undefined,
  field: Field,
  hasPerm: (perm: string) => boolean
): boolean {
  if (!collection || collection.source !== 'content_type') return false;
  if (collection.write_permission && !hasPerm(collection.write_permission)) return false;
  if (!collection.write_permission && !hasPerm('admin.content.write')) return false;
  if (field.write_permission && !hasPerm(field.write_permission)) return false;
  if (isServerManagedField(collection, field)) return false;
  if (field.widget === 'media' || field.widget === 'textarea' || field.widget === 'lines') return false;
  if (field.kind === 'relation') {
    const card = field.relation?.cardinality ?? (field.relation?.many ? 'many' : 'one');
    return card === 'one' && Boolean(field.relation?.collection);
  }
  return (
    field.kind === 'text' ||
    field.kind === 'number' ||
    field.kind === 'boolean' ||
    field.kind === 'select' ||
    field.kind === 'date' ||
    field.kind === 'datetime'
  );
}

export function isCellLocked(field: Field, _item: ContentItem): boolean {
  // Conditional read_only_when is enforced strictly server-side on PATCH (403);
  // keep cell non-blocking in client unless explicitly read_only.
  return Boolean(field.read_only);
}

export function fieldGlyph(field: Field): string {
  if (field.format === 'email') return '@';
  if (field.format === 'phone') return 'P';
  if (field.format === 'url') return '↗';
  if (field.format === 'currency') return '¤';
  if (field.format === 'percent') return '%';
  if (field.format === 'rating') return '★';
  switch (field.kind) {
    case 'number':
      return '#';
    case 'select':
      return '◎';
    case 'boolean':
      return '✓';
    case 'date':
    case 'datetime':
      return '◷';
    case 'relation':
      return '↗';
    default:
      return 'T';
  }
}

export async function copyTextQuietly(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Clipboard API may be unavailable in insecure contexts.
  }
  return false;
}
