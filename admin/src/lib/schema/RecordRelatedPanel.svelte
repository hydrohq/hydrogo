<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { router } from '$lib/router.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import RecordRelationGraph from './RecordRelationGraph.svelte';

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
  let loadingMore = $state(false);
  let hasMore = $state(false);
  let error = $state<string | null>(null);
  let viewMode = $state<'list' | 'graph'>('list');

  const PAGE_SIZE = 10;
  // Every tab load gets a token. A slow response for a tab the user already
  // left is dropped instead of overwriting the selected tab's rows.
  let loadToken = 0;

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

  async function loadRows(url: string, tabId: string, offset: number, append: boolean) {
    const token = ++loadToken;
    if (append) loadingMore = true;
    else loadingRows = true;
    error = null;
    try {
      const res = await api.get<{ data: Record<string, any>[]; metadata?: { has_more?: boolean } }>(
        `${url}/${encodeURIComponent(tabId)}`,
        { params: { limit: PAGE_SIZE, offset } }
      );
      if (token !== loadToken) return;
      const batch = Array.isArray(res?.data) ? res.data : [];
      rows = append ? [...rows, ...batch] : batch;
      hasMore = Boolean(res?.metadata?.has_more);
    } catch (err) {
      if (token !== loadToken) return;
      error = err instanceof ApiClientError ? err.message : t('schema.related.errLoad');
      if (!append) rows = [];
      hasMore = false;
    } finally {
      if (token === loadToken) {
        loadingRows = false;
        loadingMore = false;
      }
    }
  }

  function loadMore() {
    if (!baseUrl || !activeTab || loadingMore || loadingRows) return;
    void loadRows(baseUrl, activeTab.id, rows.length, true);
  }

  $effect(() => {
    if (!baseUrl) {
      tabs = [];
      rows = [];
      hasMore = false;
      return;
    }
    void loadTabs(baseUrl);
  });

  $effect(() => {
    if (!baseUrl || !activeTab) {
      rows = [];
      hasMore = false;
      return;
    }
    void loadRows(baseUrl, activeTab.id, 0, false);
  });
</script>

{#if recordId && (loadingTabs || tabs.length > 0 || error)}
  <div class="hydro-card rounded-2xl border border-border/80 bg-card p-5 space-y-3.5">
    <div class="flex items-center justify-between gap-2">
      <div class="text-xs font-semibold text-foreground">{t('schema.related.title')}</div>
      {#if tabs.length > 0}
        <div class="inline-flex items-center rounded-md border border-border bg-muted/40 p-0.5 text-[11px]">
          <button
            type="button"
            aria-pressed={viewMode === 'list'}
            onclick={() => { viewMode = 'list'; }}
            class="rounded-[4px] px-2 py-0.5 font-medium cursor-pointer transition-colors {viewMode === 'list' ? 'bg-background text-foreground shadow-2xs' : 'text-muted-foreground hover:text-foreground'}"
          >{t('schema.related.viewList')}</button>
          <button
            type="button"
            aria-pressed={viewMode === 'graph'}
            onclick={() => { viewMode = 'graph'; }}
            class="rounded-[4px] px-2 py-0.5 font-medium cursor-pointer transition-colors {viewMode === 'graph' ? 'bg-background text-foreground shadow-2xs' : 'text-muted-foreground hover:text-foreground'}"
          >{t('schema.related.viewGraph')}</button>
        </div>
      {/if}
    </div>

    {#if loadingTabs}
      <div class="text-xs text-muted-foreground">{t('schema.related.loading')}</div>
    {:else if error && tabs.length === 0}
      <p class="text-xs text-destructive">{error}</p>
    {:else if viewMode === 'graph'}
      <RecordRelationGraph
        centerLabel={recordId ?? ''}
        {tabs}
        {activeTab}
        {rows}
        {rowTitle}
        onSelectTab={(id) => { activeId = id; }}
        onOpenRecord={(col, id) => router.navigate(`/content/${col}/${id}`)}
      />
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
        <div class="text-xs text-muted-foreground">
          {activeTab ? t('schema.related.emptyTab', { label: activeTab.label || activeTab.id }) : t('schema.related.empty')}
        </div>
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
        {#if hasMore}
          <button
            type="button"
            disabled={loadingMore}
            onclick={loadMore}
            class="inline-flex items-center rounded-md border border-border px-2.5 py-1 text-xs font-medium text-foreground hover:bg-accent disabled:opacity-60 cursor-pointer"
          >
            {loadingMore ? t('schema.related.loading') : t('schema.activity.loadMore')}
          </button>
        {/if}
      {/if}
    {/if}
  </div>
{/if}
