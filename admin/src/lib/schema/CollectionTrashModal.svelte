<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import type { ApiResponse } from '$lib/api/types';
  import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import { t } from '$lib/i18n/index.svelte';

  interface TrashedEntry {
    id: string;
    collection_id: string;
    label: string;
    version: number;
    created_at: string;
    deleted_at: string;
    deleted_by?: string;
  }

  interface Props {
    open: boolean;
    collectionId: string;
    label: string;
    onclose: () => void;
    onrestored: () => void;
  }

  let { open = false, collectionId, label, onclose, onrestored }: Props = $props();

  let items = $state<TrashedEntry[]>([]);
  let loading = $state(false);
  let busyId = $state<string | null>(null);
  let error = $state('');
  let purgeTarget = $state<TrashedEntry | null>(null);
  let purging = $state(false);

  const basePath = $derived(`/api/v1/admin/content-trash/${encodeURIComponent(collectionId)}`);

  async function loadTrash() {
    if (!collectionId) return;
    loading = true;
    error = '';
    try {
      const res = await api.get<ApiResponse<TrashedEntry[]>>(basePath, { params: { limit: 50 } });
      items = Array.isArray(res?.data) ? res.data : [];
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.trash.errLoad');
      items = [];
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    if (open) {
      void loadTrash();
    }
  });

  async function restore(item: TrashedEntry) {
    busyId = item.id;
    error = '';
    try {
      await api.post(`${basePath}/${encodeURIComponent(item.id)}/restore`, {});
      items = items.filter((r) => r.id !== item.id);
      onrestored();
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.trash.errRestore');
    } finally {
      busyId = null;
    }
  }

  async function confirmPurge() {
    if (!purgeTarget) return;
    purging = true;
    error = '';
    try {
      await api.delete(`${basePath}/${encodeURIComponent(purgeTarget.id)}`);
      items = items.filter((r) => r.id !== purgeTarget!.id);
      purgeTarget = null;
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.trash.errPurge');
      purgeTarget = null;
    } finally {
      purging = false;
    }
  }

  function fmtDate(iso: string): string {
    try {
      return new Date(iso).toLocaleString();
    } catch {
      return iso;
    }
  }
</script>

<Modal
  {open}
  size="xl"
  {onclose}
  title={t('schema.trash.title', { name: label })}
>
  <div class="space-y-3">
    <p class="text-xs text-muted-foreground">{t('schema.trash.description')}</p>

    {#if error}
      <div class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive" role="alert">
        {error}
      </div>
    {/if}

    {#if loading}
      <p class="py-8 text-center text-xs text-muted-foreground">{t('common.loading')}</p>
    {:else if items.length === 0}
      <p class="py-8 text-center text-xs text-muted-foreground">{t('schema.trash.empty')}</p>
    {:else}
      <div class="divide-y divide-border rounded-lg border border-border overflow-hidden">
        {#each items as item (item.id)}
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2 px-3 py-2.5 bg-card">
            <div class="min-w-0">
              <div class="text-xs font-medium text-foreground truncate">{item.label || item.id}</div>
              <div class="text-[11px] text-muted-foreground flex flex-wrap gap-2">
                <span class="font-mono">{item.id}</span>
                <span>{fmtDate(item.deleted_at)}</span>
                {#if item.deleted_by}<span>{item.deleted_by}</span>{/if}
              </div>
            </div>
            <div class="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                disabled={busyId === item.id}
                onclick={() => restore(item)}
                class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground cursor-pointer disabled:opacity-50"
              >{t('schema.trash.restore')}</button>
              <button
                type="button"
                disabled={busyId === item.id}
                onclick={() => { purgeTarget = item; }}
                class="h-7 px-2.5 rounded-md border border-destructive/30 bg-background hover:bg-destructive/10 text-xs font-medium text-destructive cursor-pointer disabled:opacity-50"
              >{t('schema.trash.purge')}</button>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</Modal>

<ConfirmDialog
  open={purgeTarget !== null}
  title={t('schema.trash.purgeTitle')}
  description={t('schema.trash.purgeDesc', { label: purgeTarget?.label || purgeTarget?.id || '' })}
  confirmLabel={t('schema.trash.purge')}
  loading={purging}
  onconfirm={confirmPurge}
  oncancel={() => { purgeTarget = null; }}
/>
