<script lang="ts">
  import { statusLabel } from '$lib/i18n/labels';
  import { t } from '$lib/i18n/index.svelte';
  import { onMount } from 'svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import { router } from '$lib/router.svelte';
  import type { ApiResponse } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
  import NewsTaxonomyModal from './NewsTaxonomyModal.svelte';

  interface NewsRow {
    id: string;
    slug: string;
    title: string;
    category?: string;
    author_name?: string;
    featured?: boolean;
    status: 'draft' | 'scheduled' | 'published' | 'retracted';
    created_at: string;
    updated_at: string;
    views?: number;
  }

  const PAGE_SIZE = 25;
  let items = $state<NewsRow[]>([]);
  let total = $state(0);
  let offset = $state(0);
  let loading = $state(true);
  let loadError = $state<string | null>(null);
  let statusFilter = $state('');
  let search = $state('');
  let taxonomyOpen = $state(false);
  let deleteTarget = $state<{ id: string; title: string } | null>(null);
  let deleteLoading = $state(false);

  const filteredNews = $derived.by(() => {
    let list = items;
    if (statusFilter) {
      list = list.filter((i) => i.status === statusFilter);
    }
    if (search.trim()) {
      const q = search.toLowerCase();
      list = list.filter((i) => i.title.toLowerCase().includes(q) || i.slug.toLowerCase().includes(q));
    }
    return list;
  });

  async function loadNews(nextOffset = offset) {
    loading = true;
    loadError = null;
    try {
      const res = await api.get<ApiResponse<NewsRow[]>>('/api/v1/admin/news', {
        params: { limit: PAGE_SIZE, offset: nextOffset },
      });
      if (res && res.data) {
        items = Array.isArray(res.data) ? res.data : [];
        offset = nextOffset;
        const metaTotal = res.metadata?.total ?? res.meta?.total;
        total = typeof metaTotal === 'number' ? metaTotal : Math.max(nextOffset + items.length, items.length);
      }
    } catch (e: any) {
      const reqId = e instanceof ApiClientError && e.requestId ? ` (${e.requestId})` : '';
      loadError = (e?.message || t('news.list.loading')) + reqId;
      items = [];
    } finally {
      loading = false;
    }
  }

  function promptDelete(id: string, title: string, e: MouseEvent) {
    e.stopPropagation();
    deleteTarget = { id, title };
  }

  async function confirmDelete() {
    if (!deleteTarget) return;
    deleteLoading = true;
    try {
      await api.delete(`/api/v1/admin/trash/news/${deleteTarget.id}`);
      deleteTarget = null;
      await loadNews();
    } catch (err: any) {
      const reqId = err instanceof ApiClientError && err.requestId ? ` (${err.requestId})` : '';
      loadError = (err?.message || t('common.delete')) + reqId;
    } finally {
      deleteLoading = false;
    }
  }

  onMount(() => {
    loadNews();
  });
</script>

<ConfirmDialog
  open={!!deleteTarget}
  title={t('news.list.deleteTitle')}
  description={t('news.list.deleteDescription', { title: deleteTarget?.title ?? '' })}
  confirmLabel={t('news.list.deleteConfirm')}
  variant="destructive"
  loading={deleteLoading}
  onconfirm={confirmDelete}
  oncancel={() => { if (!deleteLoading) deleteTarget = null; }}
/>

<NewsTaxonomyModal
  open={taxonomyOpen}
  onclose={() => { taxonomyOpen = false; }}
/>

<div class="flex flex-1 flex-col">
  <div class="@container/main flex flex-1 flex-col gap-2">
    <div class="flex flex-col gap-4 md:gap-6">
      <!-- Toolbar (exact shadcn Tabs + Search + CTAs layout) -->
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <!-- Segmented Status Tabs -->
        <div class="inline-flex h-9 items-center justify-center rounded-lg bg-muted p-1 text-muted-foreground overflow-x-auto max-w-full">
          <button
            type="button"
            class="inline-flex items-center justify-center whitespace-nowrap rounded-md px-3 py-1 text-xs font-medium ring-offset-background transition-all cursor-pointer {statusFilter === '' ? 'bg-background text-foreground shadow-xs' : 'hover:bg-background/50 hover:text-foreground'}"
            onclick={() => { statusFilter = ''; }}
          >
            {t('news.list.all')}
          </button>
          <button
            type="button"
            class="inline-flex items-center justify-center whitespace-nowrap rounded-md px-3 py-1 text-xs font-medium ring-offset-background transition-all cursor-pointer {statusFilter === 'published' ? 'bg-background text-foreground shadow-xs' : 'hover:bg-background/50 hover:text-foreground'}"
            onclick={() => { statusFilter = 'published'; }}
          >
            {t('common.published')}
          </button>
          <button
            type="button"
            class="inline-flex items-center justify-center whitespace-nowrap rounded-md px-3 py-1 text-xs font-medium ring-offset-background transition-all cursor-pointer {statusFilter === 'draft' ? 'bg-background text-foreground shadow-xs' : 'hover:bg-background/50 hover:text-foreground'}"
            onclick={() => { statusFilter = 'draft'; }}
          >
            {t('news.list.drafts')}
          </button>
          <button
            type="button"
            class="inline-flex items-center justify-center whitespace-nowrap rounded-md px-3 py-1 text-xs font-medium ring-offset-background transition-all cursor-pointer {statusFilter === 'scheduled' ? 'bg-background text-foreground shadow-xs' : 'hover:bg-background/50 hover:text-foreground'}"
            onclick={() => { statusFilter = 'scheduled'; }}
          >
            {t('common.scheduled')}
          </button>
        </div>

        <!-- Search, Taxonomy & Add Article CTA -->
        <div class="flex items-center gap-2">
          <div class="relative w-44 sm:w-56">
            <svg class="absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <circle cx="11" cy="11" r="8"></circle>
              <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
            </svg>
            <input
              type="search"
              placeholder={t('news.list.filter')}
              bind:value={search}
              class="h-8 w-full rounded-md border border-input bg-background pl-8 pr-3 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring shadow-xs"
            />
          </div>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer shrink-0 shadow-xs"
            onclick={() => { taxonomyOpen = true; }}
            title={t('news.list.manageTaxonomy')}
          >
            <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M20.59 13.41l-7.17 7.17a2 2 0 0 1-2.83 0L2 12V2h10l8.59 8.59a2 2 0 0 1 0 2.82z"></path>
              <line x1="7" y1="7" x2="7.01" y2="7"></line>
            </svg>
            <span class="hidden sm:inline">{t('news.list.taxonomy')}</span>
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 h-8 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium shadow-xs cursor-pointer shrink-0 transition-colors"
            onclick={() => router.navigate('/news/new')}
          >
            <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="12" y1="5" x2="12" y2="19"></line>
              <line x1="5" y1="12" x2="19" y2="12"></line>
            </svg>
            <span>{t('news.list.add')}</span>
          </button>
        </div>
      </div>

      <!-- Table Container -->
      <div class="">
        {#if loadError}
          <div class="mb-3 p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs" role="alert">
            {loadError}
          </div>
        {/if}
        <div class="overflow-hidden rounded-xl border border-border bg-card shadow-xs">
          {#if loading}
            <div class="p-12 text-center text-xs text-muted-foreground">
              {t('news.list.loading')}
            </div>
          {:else if filteredNews.length === 0}
            <div class="p-12 text-center text-xs text-muted-foreground flex flex-col items-center justify-center gap-3">
              <p>{t('news.list.empty')}</p>
              <button
                type="button"
                class="inline-flex items-center gap-1.5 h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer"
                onclick={() => router.navigate('/news/new')}
              >
                {t('news.list.writeFirst')}
              </button>
            </div>
          {:else}
            <div class="overflow-x-auto">
              <table class="w-full text-left text-sm text-foreground caption-bottom">
                <thead class="sticky top-0 z-10 bg-muted/50 border-b border-border text-xs text-muted-foreground font-medium">
                  <tr>
                    <th class="h-10 px-4 font-medium">{t('common.title')}</th>
                    <th class="h-10 px-4 font-medium">{t('common.category')}</th>
                    <th class="h-10 px-4 font-medium">{t('common.author')}</th>
                    <th class="h-10 px-4 font-medium">{t('common.status')}</th>
                    <th class="h-10 px-4 font-medium">{t('common.date')}</th>
                    <th class="h-10 w-24 px-4 font-medium text-right">{t('common.actions')}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-border">
                  {#each filteredNews as item (item.id)}
                    <tr
                      class="hover:bg-muted/50 transition-colors cursor-pointer"
                      onclick={() => router.navigate(`/news/${item.id}`)}
                    >
                      <td class="px-4 py-3 font-medium text-foreground max-w-sm">
                        <div class="flex items-center gap-2">
                          {#if item.featured}
                            <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" class="size-3.5 text-amber-500 shrink-0" aria-label={t('news.featured')}><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>
                          {/if}
                          <span class="truncate">{item.title}</span>
                        </div>
                        <span class="text-xs font-mono text-muted-foreground">/{item.slug}</span>
                      </td>
                      <td class="px-4 py-3 text-xs text-muted-foreground">
                        {#if item.category}
                          <span class="inline-flex items-center rounded-md border border-border px-2 py-0.5 text-xs font-medium text-foreground bg-muted/50">
                            {item.category}
                          </span>
                        {:else}
                          —
                        {/if}
                      </td>
                      <td class="px-4 py-3 text-xs text-muted-foreground">
                        {item.author_name || t('news.list.defaultAuthor')}
                      </td>
                      <td class="px-4 py-3">
                        <Badge
                          variant={item.status === 'published' ? 'success' : item.status === 'scheduled' ? 'secondary' : item.status === 'retracted' ? 'destructive' : 'outline'}
                          size="sm"
                        >
                          {statusLabel(item.status)}
                        </Badge>
                      </td>
                      <td class="px-4 py-3 text-xs text-muted-foreground">
                        {new Date(item.created_at).toLocaleDateString()}
                      </td>
                      <td class="px-4 py-3 text-right">
                        <div class="inline-flex items-center gap-1">
                          <button
                            type="button"
                            class="size-7 inline-flex items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground transition-colors"
                            onclick={(e) => { e.stopPropagation(); router.navigate(`/news/${item.id}`); }}
                            title={t('common.edit')}
                          >
                            <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 20h9"></path><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"></path></svg>
                          </button>
                          <button
                            type="button"
                            class="size-7 inline-flex items-center justify-center rounded-md text-muted-foreground hover:bg-destructive/10 hover:text-destructive transition-colors cursor-pointer"
                            onclick={(e) => promptDelete(item.id, item.title, e)}
                            title={t('common.delete')}
                          >
                            <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M3 6h18"></path><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"></path><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"></path></svg>
                          </button>
                        </div>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>

            <!-- Footer Pagination / Stats -->
            <div class="flex items-center justify-between px-4 py-3 border-t border-border text-xs text-muted-foreground">
              <span>{t('news.list.showing', { shown: filteredNews.length, total })}</span>
              <div class="flex items-center gap-2">
                <button
                  type="button"
                  disabled={offset === 0 || loading}
                  onclick={() => loadNews(Math.max(0, offset - PAGE_SIZE))}
                  class="h-7 px-2.5 rounded-md border border-input bg-background text-xs font-medium hover:bg-accent disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer"
                >
                  {t('common.previous')}
                </button>
                <button
                  type="button"
                  disabled={offset + items.length >= total || items.length < PAGE_SIZE || loading}
                  onclick={() => loadNews(offset + PAGE_SIZE)}
                  class="h-7 px-2.5 rounded-md border border-input bg-background text-xs font-medium hover:bg-accent disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer"
                >
                  {t('common.next')}
                </button>
              </div>
            </div>
          {/if}
        </div>
      </div>
    </div>
  </div>
</div>
