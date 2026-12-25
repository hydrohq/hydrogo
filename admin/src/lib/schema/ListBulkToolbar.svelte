<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { auth } from '$lib/stores/auth.svelte';
  import { confirmAction } from '$lib/confirm';
  import { actionButtonClasses, resolveConfirmPrompt } from './confirm';
  import { t } from '$lib/i18n/index.svelte';
  import type { CollectionAction, Field } from '$lib/api/types';
  import ActionInputModal from './ActionInputModal.svelte';
  import BulkEditModal from './BulkEditModal.svelte';
  import RecordMergeModal from './RecordMergeModal.svelte';

  interface Props {
    selectedIds: string[];
    items: Record<string, any>[];
    fields: Field[];
    endpoint: string;
    collectionType?: string;
    bulkActions?: CollectionAction[];
    onclear: () => void;
    ondelete: () => void;
    onmutated: () => void;
  }

  let {
    selectedIds,
    items,
    fields,
    endpoint,
    collectionType = '',
    bulkActions = [],
    onclear,
    ondelete,
    onmutated,
  }: Props = $props();

  let editOpen = $state(false);
  let mergeOpen = $state(false);
  let runningActionId = $state<string | null>(null);
  let modalAction = $state<CollectionAction | null>(null);
  let actionError = $state<string | null>(null);

  const allowedBulkActions = $derived(
    bulkActions.filter((act) => Boolean(act.id) && (!act.permission || auth.hasPermission(act.permission)))
  );

  const selectedRecords = $derived(items.filter((item) => selectedIds.includes(String(item.id))));
  const versions = $derived.by(() => {
    const map: Record<string, number> = {};
    for (const rec of selectedRecords) {
      if (rec?.id && rec?.version) map[String(rec.id)] = Number(rec.version);
    }
    return map;
  });

  function newIdempotencyKey(): string {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
      return crypto.randomUUID();
    }
    return `blk-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  }

  async function runBulkAction(act: CollectionAction, inputs: Record<string, unknown>) {
    if (!act.id || !collectionType) return;
    runningActionId = act.id;
    actionError = null;
    try {
      await api.post(
        `/api/v1/admin/content-bulk-actions/${encodeURIComponent(collectionType)}/${encodeURIComponent(act.id)}`,
        { ids: selectedIds, versions, inputs },
        { headers: { 'Idempotency-Key': newIdempotencyKey() } }
      );
      modalAction = null;
      onmutated();
    } catch (err) {
      actionError = err instanceof ApiClientError ? err.message : t('schema.action.failed');
    } finally {
      runningActionId = null;
    }
  }

  async function triggerBulkAction(act: CollectionAction) {
    actionError = null;
    if (act.inputs && act.inputs.length > 0) {
      modalAction = act;
      return;
    }
    const prompt = resolveConfirmPrompt(act.confirm, {
      defaultEnabled: false,
      title: act.label,
      confirmLabel: act.label,
      style: act.style,
    });
    if (prompt && !(await confirmAction({ ...prompt, cancelLabel: t('common.cancel') }))) return;
    await runBulkAction(act, {});
  }

  async function submitModalAction(vals: Record<string, unknown>) {
    if (!modalAction) return;
    const act = modalAction;
    const prompt = resolveConfirmPrompt(act.confirm, {
      defaultEnabled: false,
      title: act.label,
      confirmLabel: act.label,
      style: act.style,
    });
    if (prompt && !(await confirmAction({ ...prompt, cancelLabel: t('common.cancel') }))) return;
    await runBulkAction(act, vals);
  }
</script>

{#if selectedIds.length > 0}
  <div class="flex flex-wrap items-center justify-between gap-3 border-b border-border bg-muted/40 px-4 py-2 text-xs lg:px-5">
    <div class="flex items-center gap-2">
      <span>{t('schema.selected', { count: selectedIds.length })}</span>
      {#if actionError}
        <span class="text-destructive" role="alert">{actionError}</span>
      {/if}
    </div>
    <div class="flex flex-wrap items-center gap-2">
      {#each allowedBulkActions as act (act.id)}
        <button
          type="button"
          disabled={runningActionId === act.id}
          class={actionButtonClasses(act.style, 'h-7 px-2.5 rounded-md border text-xs font-medium transition-colors cursor-pointer disabled:opacity-50')}
          onclick={() => void triggerBulkAction(act)}
        >{runningActionId === act.id ? t('schema.action.running') : act.label}</button>
      {/each}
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

{#if modalAction}
  <ActionInputModal
    open={true}
    title={modalAction.label}
    inputs={modalAction.inputs ?? []}
    submitting={runningActionId === modalAction.id}
    error={actionError}
    onclose={() => { modalAction = null; actionError = null; }}
    onsubmit={(vals) => void submitModalAction(vals)}
  />
{/if}
