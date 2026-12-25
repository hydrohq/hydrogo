<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import type { Field } from '$lib/api/types';
  import BulkEditModal from './BulkEditModal.svelte';
  import RecordMergeModal from './RecordMergeModal.svelte';

  interface Props {
    selectedIds: string[];
    items: Record<string, any>[];
    fields: Field[];
    endpoint: string;
    onclear: () => void;
    ondelete: () => void;
    onmutated: () => void;
  }

  let { selectedIds, items, fields, endpoint, onclear, ondelete, onmutated }: Props = $props();

  let editOpen = $state(false);
  let mergeOpen = $state(false);

  const selectedRecords = $derived(items.filter((item) => selectedIds.includes(String(item.id))));
  const versions = $derived.by(() => {
    const map: Record<string, number> = {};
    for (const rec of selectedRecords) {
      if (rec?.id && rec?.version) map[String(rec.id)] = Number(rec.version);
    }
    return map;
  });
</script>

{#if selectedIds.length > 0}
  <div class="flex flex-wrap items-center justify-between gap-3 border-b border-border bg-muted/40 px-4 py-2 text-xs lg:px-5">
    <span>{t('schema.selected', { count: selectedIds.length })}</span>
    <div class="flex flex-wrap items-center gap-2">
      <button
        type="button"
        class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent cursor-pointer"
        onclick={() => { editOpen = true; }}
      >{t('schema.bulkEdit.button')}</button>
      {#if selectedIds.length === 2 && selectedRecords.length === 2}
        <button
          type="button"
          class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent cursor-pointer"
          onclick={() => { mergeOpen = true; }}
        >{t('schema.merge.button')}</button>
      {/if}
      <button
        type="button"
        class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent cursor-pointer"
        onclick={onclear}
      >{t('schema.clearSelection')}</button>
      <button
        type="button"
        class="h-7 px-2.5 rounded-md bg-destructive text-white hover:bg-destructive/90 cursor-pointer"
        onclick={ondelete}
      >{t('schema.bulkDelete')}</button>
    </div>
  </div>
{/if}

<BulkEditModal
  open={editOpen}
  {endpoint}
  ids={selectedIds}
  {versions}
  {fields}
  onclose={() => { editOpen = false; }}
  ondone={() => { editOpen = false; onmutated(); }}
/>

<RecordMergeModal
  open={mergeOpen}
  {endpoint}
  records={selectedRecords}
  {fields}
  onclose={() => { mergeOpen = false; }}
  ondone={() => { mergeOpen = false; onmutated(); }}
/>
