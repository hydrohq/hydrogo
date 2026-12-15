<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import { formatDateTime, isDateTimeString } from './format';

  export interface ActivityChangeItem {
    field: string;
    label?: string;
    from?: unknown;
    to?: unknown;
  }

  export interface ActivityEntryItem {
    kind: string;
    id?: string;
    action: string;
    actor?: string;
    at: string;
    version?: number;
    changes?: ActivityChangeItem[];
  }

  interface Props {
    endpoint: string;
    recordId?: string;
  }

  let { endpoint, recordId }: Props = $props();

  let entries = $state<ActivityEntryItem[]>([]);
  let hasMore = $state(false);
  let loading = $state(false);
  let loadingMore = $state(false);
  let error = $state<string | null>(null);

  const baseUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/activity` : ''
  );

  function formatValue(val: unknown): string {
    if (val === null || val === undefined || val === '') return '—';
    if (typeof val === 'object') return JSON.stringify(val);
    if (isDateTimeString(val)) return formatDateTime(val);
    return String(val);
  }

  function formatTime(iso: string): string {
    try {
      return new Date(iso).toLocaleString();
    } catch {
      return iso;
    }
  }

  async function loadPage(url: string, offset: number, append: boolean) {
    if (append) loadingMore = true;
    else loading = true;
    error = null;
    try {
      const res = await api.get<{
        data: ActivityEntryItem[];
        metadata?: { has_more?: boolean };
        meta?: { has_more?: boolean };
      }>(url, { params: { limit: 20, offset } });
      const batch = Array.isArray(res?.data) ? res.data : [];
      entries = append ? [...entries, ...batch] : batch;
      // The API envelope is `metadata`; `meta` stays as a fallback for older
      // responses so a page would never stop paging.
      hasMore = Boolean(res?.metadata?.has_more ?? res?.meta?.has_more);
    } catch (err) {
      if (err instanceof ApiClientError && err.status === 404) {
        entries = [];
        hasMore = false;
        return;
      }
      error = err instanceof ApiClientError ? err.message : t('schema.activity.errLoad');
    } finally {
      loading = false;
      loadingMore = false;
    }
  }

  $effect(() => {
    if (!baseUrl) {
      entries = [];
      hasMore = false;
      return;
    }
    void loadPage(baseUrl, 0, false);
  });
</script>

{#if recordId}
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-3">
    <div class="text-xs font-semibold text-foreground">{t('schema.activity.title')}</div>

    {#if loading}
      <div class="text-xs text-muted-foreground">{t('schema.activity.loading')}</div>
    {:else if error}
      <p class="text-xs text-destructive">{error}</p>
    {:else if entries.length === 0}
      <div class="text-xs text-muted-foreground">{t('schema.activity.empty')}</div>
    {:else}
      <div class="space-y-3">
        {#each entries as entry, idx (`${entry.kind}-${entry.id ?? idx}-${entry.at}`)}
          <div class="border-l-2 border-border pl-3 space-y-1 text-xs">
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="font-medium text-foreground truncate">{entry.action}</span>
                {#if entry.version}
                  <Badge variant="outline" size="sm">v{entry.version}</Badge>
                {/if}
              </div>
              <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(entry.at)}</span>
            </div>
            {#if entry.actor}
              <div class="text-[11px] text-muted-foreground">{entry.actor}</div>
            {/if}
            {#if entry.changes && entry.changes.length > 0}
              <div class="space-y-0.5 pt-1">
                {#each entry.changes as change (change.field)}
                  <div class="text-[11px] text-muted-foreground">
                    <span class="font-medium text-foreground">{change.label || change.field}:</span>
                    <span>{formatValue(change.from)}</span>
                    <span> → </span>
                    <span class="text-foreground">{formatValue(change.to)}</span>
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        {/each}
      </div>

      {#if hasMore}
        <button
          type="button"
          disabled={loadingMore}
          onclick={() => baseUrl && loadPage(baseUrl, entries.length, true)}
          class="w-full h-8 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground cursor-pointer transition-colors disabled:opacity-50"
        >{loadingMore ? t('schema.activity.loading') : t('schema.activity.loadMore')}</button>
      {/if}
    {/if}
  </div>
{/if}
