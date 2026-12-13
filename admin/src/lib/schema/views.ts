import type { Collection, ContentItem, KanbanView } from '$lib/api/types';

/**
 * Merges a ViewTab's resolved query-string fragment (`resolved_filter || filter`)
 * into a flat params object without clobbering `limit`/`offset`/`search`.
 */
export function applyTabFilter(
  params: Record<string, string | number>,
  filterFragment?: string | null
): Record<string, string | number> {
  if (!filterFragment) return params;
  const parsed = new URLSearchParams(filterFragment);
  for (const [key, val] of parsed.entries()) {
    if (key === 'limit' || key === 'offset') continue;
    params[key] = val;
  }
  return params;
}

/**
 * Returns the ordered Kanban column keys from `kanban.columns` or the backing
 * select field's options.
 */
export function kanbanColumns(collection: Collection | undefined, kanban: KanbanView): string[] {
  if (kanban.columns && kanban.columns.length > 0) return kanban.columns;
  const field = (collection?.fields ?? []).find((f) => (f.id || f.name) === kanban.field);
  if (!field?.options) return [];
  return field.options.map((opt) => (typeof opt === 'string' ? opt : String(opt.value)));
}

export function kanbanCardTitle(
  item: ContentItem | Record<string, unknown>,
  kanban: KanbanView,
  fallbackTitleField?: string
): string {
  const key = kanban.title_field || fallbackTitleField;
  if (key && item[key] !== undefined && item[key] !== null && item[key] !== '') {
    return String(item[key]);
  }
  return String(item.title || item.name || item.slug || item.id || '');
}
