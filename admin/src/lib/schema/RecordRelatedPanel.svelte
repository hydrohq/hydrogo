<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { router } from '$lib/router.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';

  export interface RelatedTab {
    id: string;
    label: string;
    collection: string;
    field: string;
    count: number;
  }

  interface Props {
    endpoint: string;
    recordId?: string;
  }

  let { endpoint, recordId }: Props = $props();

  let tabs = $state<RelatedTab[]>([]);
  let activeId = $state<string>('');
  let rows = $state<Record<string, any>[]>([]);
  let loadingTabs = $state(false);
  let loadingRows = $state(false);
  let error = $state<string | null>(null);

  const activeTab = $derived(tabs.find((tab) => tab.id === activeId) ?? tabs[0]);
  const baseUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/related` : ''
  );

  function rowTitle(row: Record<string, any>, collectionId: string): string {
    const col = schema.getCollection(collectionId);
    const titleField = col?.title_field;
    if (titleField && row[titleField]) return String(row[titleField]);
    for (const key of ['title', 'name', 'number', 'code', 'slug']) {
      if (row[key]) return String(row[key]);
    }
    return String(row.id ?? '—');
  }

  async function loadTabs(url: string) {
    loadingTabs = true;
    error = null;
    try {
      const res = await api.get<{ data: RelatedTab[] }>(url);
      tabs = Array.isArray(res?.data) ? res.data : [];
      activeId = tabs[0]?.id ?? '';
    } catch (err) {
      if (err instanceof ApiClientError && err.status === 404) {
        tabs = [];
        return;
      }
      error = err instanceof ApiClientError ? err.message : t('schema.related.errLoad');
    } finally {
      loadingTabs = false;
    }
  }

  async function loadRows(url: string, tabId: string) {
    loadingRows = true;
    error = null;
    try {
      const res = await api.get<{ data: Record<string, any>[] }>(`${url}/${encodeURIComponent(tabId)}`, {
        params: { limit: 10, offset: 0 },
      });
      rows = Array.isArray(res?.data) ? res.data : [];
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.related.errLoad');
      rows = [];
    } finally {
      loadingRows = false;
    }
  }

  $effect(() => {
    if (!baseUrl) {
      tabs = [];
      rows = [];
      return;
    }
    void loadTabs(baseUrl);
  });

  $effect(() => {
    if (!baseUrl || !activeTab) {
      rows = [];
      return;
    }
    void loadRows(baseUrl, activeTab.id);
  });
</script>

{#if recordId && (loadingTabs || tabs.length > 0)}
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-3">
    <div class="text-xs font-semibold text-foreground">{t('schema.related.title')}</div>

    {#if loadingTabs}
      <div class="text-xs text-muted-foreground">{t('schema.related.loading')}</div>
    {:else}
      <div class="flex flex-wrap gap-1.5 border-b border-border pb-2.5">
        {#each tabs as tab (tab.id)}
          <button
            type="button"
            onclick={() => { activeId = tab.id; }}
            class="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium cursor-pointer transition-colors {activeTab?.id === tab.id ? 'bg-primary text-primary-foreground' : 'bg-muted/50 text-foreground hover:bg-accent'}"
          >
            <span>{tab.label}</span>
            <span class="tabular-nums opacity-80">({tab.count})</span>
          </button>
        {/each}
      </div>

      {#if error}
        <p class="text-xs text-destructive">{error}</p>
      {:else if loadingRows}
        <div class="text-xs text-muted-foreground">{t('schema.related.loading')}</div>
      {:else if rows.length === 0}
        <div class="text-xs text-muted-foreground">{t('schema.related.empty')}</div>
      {:else if activeTab}
        <div class="divide-y divide-border rounded-lg border border-border bg-background">
          {#each rows as row (row.id)}
            <button
              type="button"
              onclick={() => router.navigate(`/content/${activeTab.collection}/${row.id}`)}
              class="w-full flex items-center justify-between gap-3 px-3 py-2 text-left text-xs hover:bg-accent/50 transition-colors cursor-pointer"
            >
              <span class="truncate font-medium text-foreground">{rowTitle(row, activeTab.collection)}</span>
              <div class="flex items-center gap-2 shrink-0">
                {#if row.status}
                  <Badge variant="outline" size="sm">{row.status}</Badge>
                {/if}
                <span class="text-muted-foreground">→</span>
              </div>
            </button>
          {/each}
        </div>
      {/if}
    {/if}
  </div>
{/if}
