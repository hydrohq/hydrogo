import type { Field } from '$lib/api/types';

export type LineRow = Record<string, unknown>;

export function isComputedLineCell(field: Field, cellId: string): boolean {
  if (!cellId) return false;
  return (
    cellId === field.total_field ||
    cellId === field.net_total_field ||
    cellId === field.tax_total_field
  );
}

export function emptyLineRow(field: Field): LineRow {
  const row: LineRow = {};
  for (const cell of field.fields ?? []) {
    const key = cell.id || cell.name || '';
    if (!key) continue;
    if (isComputedLineCell(field, key) || cell.read_only) continue;
    if (cell.kind === 'boolean') row[key] = false;
    else row[key] = '';
  }
  return row;
}

export function canAddLineRow(count: number, field: Field, readOnly = false): boolean {
  if (readOnly) return false;
  if (field.max_rows !== undefined && field.max_rows > 0 && count >= field.max_rows) {
    return false;
  }
  return true;
}

export function canRemoveLineRow(count: number, field: Field, readOnly = false): boolean {
  if (readOnly) return false;
  if (field.min_rows !== undefined && field.min_rows > 0 && count <= field.min_rows) {
    return false;
  }
  return count > 0;
}

/**
 * Prepares line rows for submission: keeps an array of plain objects, converts
 * number/boolean cells, and omits derived `total_field` values so the server
 * remains authoritative for exact decimal math.
 */
export function sanitizeLinesRows(rawRows: unknown, field: Field): LineRow[] {
  if (!Array.isArray(rawRows)) return [];
  const cells = field.fields ?? [];
  return rawRows
    .filter((item): item is LineRow => Boolean(item) && typeof item === 'object' && !Array.isArray(item))
    .map((item) => {
      const clean: LineRow = {};
      for (const cell of cells) {
        const key = cell.id || cell.name || '';
        if (!key) continue;
        if (isComputedLineCell(field, key) || cell.read_only) {
          continue;
        }
        const val = item[key];
        if (cell.kind === 'number') {
          if (val !== '' && val !== null && val !== undefined) {
            const num = Number(val);
            if (!Number.isNaN(num)) clean[key] = num;
          }
        } else if (cell.kind === 'boolean') {
          clean[key] = Boolean(val);
        } else if (val !== undefined && val !== null) {
          clean[key] = val;
        }
      }
      return clean;
    });
}
