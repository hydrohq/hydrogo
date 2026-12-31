<script lang="ts">
  import { onDestroy } from 'svelte';
  import type { Collection, ContentItem, Field } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { statusLabel } from '$lib/i18n/labels';
  import { auth } from '$lib/stores/auth.svelte';
  import type { CalcMetric } from './aggregateQuery';
  import { clampColumnWidth, loadColumnWidths, saveColumnWidths } from './columnWidths';
  import InlineEditableCell from './InlineEditableCell.svelte';
  import { usesDrafts } from './publication';
  import { isFieldReadOnly } from './fieldConditions';
  import { canInlineEditField, fieldGlyph, fieldKeyOf } from './semanticFormats';
  import TableCalculateFooter from './TableCalculateFooter.svelte';

  interface Props {
    collection: Collection;
    fields: Field[];
    items: ContentItem[];
    bulkEnabled: boolean;
    hasStatus: boolean;
    sortField: string;
    allShownSelected: boolean;
    selected: Record<string, boolean>;
    slugLookup: Record<string, Record<string, string>>;
    actingId: string | null;
    endpoint: string;
    aggregateFilterParams: Record<string, string | number>;
    refreshKey: number;
    calcMetrics: Record<string, CalcMetric>;
    canSortField: (f: Field) => boolean;
    onToggleSort: (key: string) => void;
    onToggleAll: () => void;
    onPreview: (item: ContentItem) => void;
    onTogglePublication: (item: ContentItem, e: MouseEvent) => void;
    onEdit: (id: string, e: MouseEvent) => void;
    onDelete: (id: string, e: MouseEvent) => void;
    onInlinePatch?: (item: ContentItem, fieldKey: string, nextValue: unknown) => Promise<boolean>;
  }

  let {
    collection,
    fields,
    items,
    bulkEnabled,
    hasStatus,
    sortField,
    allShownSelected,
    selected = $bindable(),
    slugLookup,
    actingId,
    endpoint,
    aggregateFilterParams,
    refreshKey,
    calcMetrics = $bindable(),
    canSortField,
    onToggleSort,
    onToggleAll,
    onPreview,
    onTogglePublication,
    onEdit,
    onDelete,
    onInlinePatch,
  }: Props = $props();

  let activeCell = $state<{ row: number; col: number } | null>(null);
  let editingCell = $state<{ rowId: string; fieldKey: string } | null>(null);
  let savingCell = $state<{ rowId: string; fieldKey: string } | null>(null);
  let colWidths = $state<Record<string, number>>({});
  let tableEl = $state<HTMLTableElement | null>(null);
  let previewTimer: ReturnType<typeof setTimeout> | null = null;

  function cancelPendingPreview() {
    if (previewTimer) {
      clearTimeout(previewTimer);
      previewTimer = null;
    }
  }

  onDestroy(cancelPendingPreview);

  $effect(() => {
    colWidths = loadColumnWidths(collection.id);
    activeCell = null;
    editingCell = null;
  });

  function isCellEditable(field: Field, item?: ContentItem): boolean {
    if (!onInlinePatch) return false;
    if (item && isFieldReadOnly(field, item)) return false;
    return canInlineEditField(collection, field, (perm) => auth.hasPermission(perm));
  }

  function focusGridCell(row: number, col: number) {
    if (row < 0 || row >= items.length || col < 0 || col >= fields.length) return;
    activeCell = { row, col };
    const td = tableEl?.querySelector<HTMLElement>(`[data-grid-row="${row}"][data-grid-col="${col}"]`);
    td?.focus();
  }

  function moveAfterCommit(rowIdx: number, colIdx: number, dir: 'next' | 'prev' | 'down' | null | undefined) {
    if (!dir) return;
    if (dir === 'down') {
      if (rowIdx + 1 < items.length) focusGridCell(rowIdx + 1, colIdx);
      return;
    }
    const step = dir === 'next' ? 1 : -1;
    let r = rowIdx;
    let c = colIdx + step;
    while (r >= 0 && r < items.length) {
      while (c >= 0 && c < fields.length) {
        if (isCellEditable(fields[c], items[r])) {
          focusGridCell(r, c);
          editingCell = { rowId: String(items[r].id), fieldKey: fieldKeyOf(fields[c]) };
          return;
        }
        c += step;
      }
      r += step;
      c = step > 0 ? 0 : fields.length - 1;
    }
  }

  async function commitInlineEdit(item: ContentItem, rowIdx: number, colIdx: number, fieldKey: string, nextValue: unknown, moveDir?: 'next' | 'prev' | 'down' | null) {
    if (!onInlinePatch) {
      editingCell = null;
      return;
    }
    savingCell = { rowId: String(item.id), fieldKey };
    try {
      const ok = await onInlinePatch(item, fieldKey, nextValue);
      editingCell = null;
      if (ok && moveDir) {
        queueMicrotask(() => moveAfterCommit(rowIdx, colIdx, moveDir));
      }
    } finally {
      savingCell = null;
    }
  }

  function handleCellKeydown(e: KeyboardEvent, item: ContentItem, rowIdx: number, colIdx: number, field: Field) {
    const key = fieldKeyOf(field);
    if (editingCell?.rowId === String(item.id) && editingCell?.fieldKey === key) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      focusGridCell(rowIdx + 1, colIdx);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      focusGridCell(rowIdx - 1, colIdx);
    } else if (e.key === 'ArrowRight') {
      e.preventDefault();
      focusGridCell(rowIdx, colIdx + 1);
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault();
      focusGridCell(rowIdx, colIdx - 1);
    } else if ((e.key === 'Enter' || e.key === 'F2') && isCellEditable(field, item)) {
      e.preventDefault();
      e.stopPropagation();
      editingCell = { rowId: String(item.id), fieldKey: key };
    }
  }

  function startResize(key: string, e: PointerEvent) {
    e.preventDefault();
    e.stopPropagation();
    const th = (e.currentTarget as HTMLElement).closest('th');
    if (!th) return;
    const startX = e.clientX;
    const startWidth = th.getBoundingClientRect().width;
    const isRtl = typeof document !== 'undefined' && document.documentElement.dir === 'rtl';

    const onMove = (ev: PointerEvent) => {
      const delta = isRtl ? startX - ev.clientX : ev.clientX - startX;
      colWidths = { ...colWidths, [key]: clampColumnWidth(startWidth + delta) };
    };
    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      saveColumnWidths(collection.id, colWidths);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
  }

  function resetWidth(key: string, e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    const next = { ...colWidths };
    delete next[key];
    colWidths = next;
    saveColumnWidths(collection.id, next);
  }
</script>

<div class="overflow-x-auto">
  <table bind:this={tableEl} class="w-full text-start text-sm text-foreground caption-bottom border-collapse">
    <thead class="sticky top-0 z-10 bg-muted/20 border-b border-border text-xs text-muted-foreground font-medium">
      <tr>
        {#if bulkEnabled}
          <th class="h-9 w-10 px-4 border-e border-border/50">
            <input type="checkbox" checked={allShownSelected} onchange={onToggleAll} aria-label={t('schema.selectAll')} />
          </th>
        {/if}
        {#each fields as field, colIdx (fieldKeyOf(field))}
          {@const key = fieldKeyOf(field)}
          {@const width = colWidths[key]}
          <th
            style={width ? `width: ${width}px; min-width: ${width}px;` : undefined}
            class="relative h-9 px-3.5 font-medium border-e border-border/50 last:border-e-0 select-none {field.kind === 'number' && field.format !== 'rating' ? 'text-end' : ''} {colIdx === 0 ? 'md:sticky md:start-0 md:z-20 md:bg-muted/95 md:backdrop-blur-xs' : ''}"
          >
            {#if canSortField(field)}
              <button
                type="button"
                class="inline-flex items-center gap-1.5 hover:text-foreground cursor-pointer"
                onclick={() => onToggleSort(key)}
              >
                <span class="text-[10px] font-mono text-muted-foreground/60 select-none" aria-hidden="true">{fieldGlyph(field)}</span>
                <span class="truncate">{field.label || key}</span>
                {#if sortField === key}
                  <span>↑</span>
                {:else if sortField === `-${key}`}
                  <span>↓</span>
                {/if}
              </button>
            {:else}
              <span class="inline-flex items-center gap-1.5">
                <span class="text-[10px] font-mono text-muted-foreground/60 select-none" aria-hidden="true">{fieldGlyph(field)}</span>
                <span class="truncate">{field.label || key}</span>
              </span>
            {/if}
            <span
              role="separator"
              aria-orientation="vertical"
              aria-label={t('schema.inline.resizeColumn', { field: field.label || key })}
              class="absolute top-0 end-0 h-full w-1.5 cursor-col-resize hover:bg-primary/40 transition-colors"
              onpointerdown={(e) => startResize(key, e)}
              ondblclick={(e) => resetWidth(key, e)}
            ></span>
          </th>
        {/each}
        {#if hasStatus}
          <th class="h-9 px-3.5 font-medium border-e border-border/50">{t('common.status')}</th>
        {/if}
        <th class="h-9 w-40 px-4 font-medium text-end">{t('common.actions')}</th>
      </tr>
    </thead>
    <tbody class="divide-y divide-border/70">
      {#each items as item, rowIdx (item.id)}
        <tr
          class="group hover:bg-muted/35 transition-colors cursor-pointer"
          onclick={() => {
            cancelPendingPreview();
            previewTimer = setTimeout(() => {
              previewTimer = null;
              if (!editingCell) onPreview(item);
            }, 220);
          }}
        >
          {#if bulkEnabled}
            <td class="w-10 px-4 py-2.5 border-e border-border/50" onclick={(e) => e.stopPropagation()}>
              <input type="checkbox" bind:checked={selected[item.id]} aria-label={t('schema.selectRow')} />
            </td>
          {/if}
          {#each fields as field, colIdx (fieldKeyOf(field))}
            {@const key = fieldKeyOf(field)}
            {@const editable = isCellEditable(field, item)}
            {@const isEditing = editingCell?.rowId === String(item.id) && editingCell?.fieldKey === key}
            {@const isSaving = savingCell?.rowId === String(item.id) && savingCell?.fieldKey === key}
            {@const isActive = activeCell?.row === rowIdx && activeCell?.col === colIdx}
            {@const width = colWidths[key]}
            <td
              tabindex="0"
              data-grid-row={rowIdx}
              data-grid-col={colIdx}
              style={width ? `width: ${width}px; min-width: ${width}px; max-width: ${width}px;` : undefined}
              class="px-3.5 py-2.5 text-xs text-foreground max-w-xs border-e border-border/50 last:border-e-0 focus:outline-none {isActive ? 'ring-1 ring-inset ring-primary/50' : ''} {colIdx === 0 ? 'md:sticky md:start-0 md:z-[5] bg-background group-hover:bg-muted/40' : ''}"
              onclick={() => { activeCell = { row: rowIdx, col: colIdx }; }}
              ondblclick={(e) => {
                cancelPendingPreview();
                if (editable) {
                  e.stopPropagation();
                  activeCell = { row: rowIdx, col: colIdx };
                  editingCell = { rowId: String(item.id), fieldKey: key };
                }
              }}
              onkeydown={(e) => handleCellKeydown(e, item, rowIdx, colIdx, field)}
            >
              <InlineEditableCell
                {item}
                {field}
                fieldKey={key}
                {slugLookup}
                {editable}
                editing={isEditing}
                saving={isSaving}
                onStartEdit={() => {
                  cancelPendingPreview();
                  activeCell = { row: rowIdx, col: colIdx };
                  editingCell = { rowId: String(item.id), fieldKey: key };
                }}
                onCommit={(nextVal, moveDir) => commitInlineEdit(item, rowIdx, colIdx, key, nextVal, moveDir)}
                onCancel={() => { editingCell = null; }}
              />
            </td>
          {/each}
          {#if hasStatus}
            <td class="px-3.5 py-2.5 border-e border-border/50">
              <Badge
                variant={item.status === 'published' ? 'success' : item.status === 'archived' ? 'destructive' : 'warning'}
                size="sm"
              >{statusLabel(item.status || 'draft')}</Badge>
            </td>
          {/if}
          <td class="px-4 py-2.5 text-end whitespace-nowrap">
            <div class="inline-flex items-center gap-1 opacity-75 group-hover:opacity-100 transition-opacity">
              {#if usesDrafts(collection)}
                <button
                  type="button"
                  disabled={actingId === String(item.id)}
                  class="h-7 px-2.5 whitespace-nowrap rounded-md border border-input bg-background text-xs font-medium hover:bg-accent transition-colors cursor-pointer disabled:opacity-50"
                  onclick={(e) => onTogglePublication(item, e)}
                >{item.status === 'published' ? t('schema.unpublish') : t('pages.editor.publish')}</button>
              {/if}
              <button
                type="button"
                class="size-7 inline-flex items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground transition-colors cursor-pointer"
                onclick={(e) => onEdit(item.id, e)}
                title={t('common.edit')}
              >
                <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 20h9"></path><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"></path></svg>
              </button>
              <button
                type="button"
                class="size-7 inline-flex items-center justify-center rounded-md text-muted-foreground hover:bg-destructive/10 hover:text-destructive transition-colors cursor-pointer"
                onclick={(e) => onDelete(item.id, e)}
                title={t('common.delete')}
              >
                <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M3 6h18"></path><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6m3 0V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"></path></svg>
              </button>
            </div>
          </td>
        </tr>
      {/each}
    </tbody>
    {#if collection.source === 'content_type' && bulkEnabled}
      <TableCalculateFooter
        {collection}
        listFields={fields}
        {endpoint}
        {bulkEnabled}
        {hasStatus}
        filterParams={aggregateFilterParams}
        {refreshKey}
        bind:selectedMetric={calcMetrics}
      />
    {/if}
  </table>
</div>
