<script lang="ts">
  import type { Collection, ContentItem, Field } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { statusLabel } from '$lib/i18n/labels';
  import type { CalcMetric } from './aggregateQuery';
  import ListCellValue from './ListCellValue.svelte';
  import { usesDrafts } from './publication';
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
  }: Props = $props();

  const fieldKey = (f: Field) => f.id || f.name || '';
</script>

<div class="overflow-x-auto">
  <table class="w-full text-left text-sm text-foreground caption-bottom">
    <thead class="sticky top-0 z-10 bg-muted/50 border-b border-border text-xs text-muted-foreground font-medium">
      <tr>
        {#if bulkEnabled}
          <th class="h-10 w-10 px-4">
            <input type="checkbox" checked={allShownSelected} onchange={onToggleAll} aria-label={t('schema.selectAll')} />
          </th>
        {/if}
        {#each fields as field (fieldKey(field))}
          {@const key = fieldKey(field)}
          <th class="h-10 px-4 font-medium {field.kind === 'number' ? 'text-right' : ''}">
            {#if canSortField(field)}
              <button
                type="button"
                class="inline-flex items-center gap-1 hover:text-foreground cursor-pointer"
                onclick={() => onToggleSort(key)}
              >
                <span>{field.label || key}</span>
                {#if sortField === key}
                  <span>↑</span>
                {:else if sortField === `-${key}`}
                  <span>↓</span>
                {/if}
              </button>
            {:else}
              {field.label || key}
            {/if}
          </th>
        {/each}
        {#if hasStatus}
          <th class="h-10 px-4 font-medium">{t('common.status')}</th>
        {/if}
        <th class="h-10 w-48 px-4 font-medium text-right">{t('common.actions')}</th>
      </tr>
    </thead>
    <tbody class="divide-y divide-border">
      {#each items as item (item.id)}
        <tr class="hover:bg-muted/50 transition-colors cursor-pointer" onclick={() => onPreview(item)}>
          {#if bulkEnabled}
            <td class="w-10 px-4 py-3" onclick={(e) => e.stopPropagation()}>
              <input type="checkbox" bind:checked={selected[item.id]} aria-label={t('schema.selectRow')} />
            </td>
          {/if}
          {#each fields as field (fieldKey(field))}
            {@const key = fieldKey(field)}
            <td class="px-4 py-3 text-xs text-foreground max-w-xs truncate">
              <ListCellValue {item} {field} fieldKey={key} {slugLookup} />
            </td>
          {/each}
          {#if hasStatus}
            <td class="px-4 py-3">
              <Badge
                variant={item.status === 'published' ? 'success' : item.status === 'archived' ? 'destructive' : 'warning'}
                size="sm"
              >{statusLabel(item.status || 'draft')}</Badge>
            </td>
          {/if}
          <td class="px-4 py-3 text-right whitespace-nowrap">
            <div class="inline-flex items-center gap-1">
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
