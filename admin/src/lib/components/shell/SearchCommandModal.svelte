<script lang="ts">
  import { i18n, t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';
  import { collectionLabel } from '$lib/i18n/labels';
  import { tick } from 'svelte';
  import { router } from '$lib/router.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { api } from '$lib/api/client';
  import type { ApiResponse } from '$lib/api/types';
  import { recordTitle } from '$lib/schema/relations';

  interface Props {
    open: boolean;
    onclose: () => void;
  }

  type SearchFilter = 'all' | 'collections' | 'commerce' | 'settings' | 'records';

  interface SearchEntry {
    title: string;
    category: string;
    path: string;
    icon: string;
    desc: string;
    group: Exclude<SearchFilter, 'all'> | 'nav';
  }

  let { open = $bindable(false), onclose }: Props = $props();

  let query = $state('');
  let activeFilter = $state<SearchFilter>('all');
  let searchInput = $state<HTMLInputElement | null>(null);
  let activeIndex = $state(0);
  let liveLoading = $state(false);
  let liveResults = $state<Array<{ title: string; subtitle: string; path: string; icon: string }>>([]);

  const moduleOn = (name: string) => !schema.schema || schema.modules[name] === true;
  const pagesEnabled = $derived(moduleOn('pages'));
  const newsEnabled = $derived(moduleOn('news'));
  const mediaEnabled = $derived(moduleOn('media'));
  const membersEnabled = $derived(moduleOn('members'));
  const commerceEnabled = $derived(schema.modules?.commerce === true);
  const siteEnabled = $derived(moduleOn('site'));
  const productsEnabled = $derived(
    commerceEnabled && ((schema.schema?.resources?.length ?? 0) === 0 || Boolean(schema.getCollection('products')))
  );
  const workflowsEnabled = $derived(schema.modules?.workflows === true);
  const ledgerEnabled = $derived(schema.modules?.ledger === true);

  const dashboardNavItems = $derived<SearchEntry[]>(
    (schema.appShell?.dashboards ?? []).map((dash) => ({
      title: dash.titles?.[i18n.locale] || dash.title,
      category: t('search.cat.navigation'),
      path: dash.path || `/dashboards/${dash.id}`,
      icon: 'dashboard',
      desc: dash.description || dash.titles?.[i18n.locale] || dash.title,
      group: 'nav',
    }))
  );

  const baseNavItems = $derived<SearchEntry[]>([
    { title: t('nav.dashboard'), category: t('search.cat.navigation'), path: '/dashboard', icon: 'dashboard', desc: t('search.desc.dashboard'), group: 'nav' },
    { title: t('nav.myWeek'), category: t('search.cat.navigation'), path: '/my-week', icon: 'dashboard', desc: t('myWeek.subtitle'), group: 'nav' },
    ...dashboardNavItems,
    ...(workflowsEnabled
      ? [
          { title: t('nav.approvals'), category: t('search.cat.navigation'), path: '/approvals', icon: 'dashboard', desc: t('approvals.subtitle'), group: 'nav' as const },
          { title: t('nav.workflows'), category: t('search.cat.settings'), path: '/workflows', icon: 'system', desc: t('workflows.subtitle'), group: 'settings' as const },
        ]
      : []),
    ...(ledgerEnabled
      ? [{ title: t('nav.ledger'), category: t('search.cat.navigation'), path: '/ledger', icon: 'collection', desc: t('ledger.subtitle'), group: 'nav' as const }]
      : []),
    ...(commerceEnabled
      ? [
          ...(productsEnabled ? [{ title: t('nav.products'), category: t('nav.store'), path: '/commerce/products', icon: 'collection', desc: t('products.search'), group: 'commerce' as const }] : []),
          { title: t('nav.orders'), category: t('nav.store'), path: '/commerce', icon: 'collection', desc: t('commerce.orders.search'), group: 'commerce' as const },
          ...(productsEnabled ? [{ title: t('nav.stock'), category: t('nav.store'), path: '/commerce/stock', icon: 'collection', desc: t('stock.title'), group: 'commerce' as const }] : []),
          { title: t('nav.discountCodes'), category: t('nav.store'), path: '/commerce/discount-codes', icon: 'collection', desc: t('commerce.discounts.title'), group: 'commerce' as const },
        ]
      : []),
    ...(pagesEnabled ? [{ title: t('nav.pages'), category: t('search.cat.navigation'), path: '/pages', icon: 'pages', desc: t('search.desc.pages'), group: 'nav' as const }] : []),
    ...(newsEnabled ? [{ title: t('nav.news'), category: t('search.cat.navigation'), path: '/news', icon: 'news', desc: t('search.desc.news'), group: 'nav' as const }] : []),
    ...(mediaEnabled ? [{ title: t('nav.media'), category: t('search.cat.navigation'), path: '/media', icon: 'media', desc: t('search.desc.media'), group: 'nav' as const }] : []),
    ...(membersEnabled ? [{ title: t('nav.members'), category: t('search.cat.navigation'), path: '/members', icon: 'members', desc: t('search.desc.members'), group: 'nav' as const }] : []),
    ...(siteEnabled ? [{ title: t('title.siteSettings'), category: t('search.cat.settings'), path: '/site', icon: 'site', desc: t('search.desc.site'), group: 'settings' as const }] : []),
    { title: t('nav.users'), category: t('search.cat.settings'), path: '/users', icon: 'users', desc: t('search.desc.users'), group: 'settings' },
    { title: t('search.systemTelemetry'), category: t('search.cat.settings'), path: '/system', icon: 'system', desc: t('search.desc.system'), group: 'settings' },
    { title: t('title.account'), category: t('search.cat.account'), path: '/account', icon: 'account', desc: t('search.desc.account'), group: 'settings' },
  ]);

  const quickActions = $derived<SearchEntry[]>([
    ...(productsEnabled ? [{ title: t('products.new'), category: t('search.cat.quick'), path: '/commerce/products/new', icon: 'add', desc: t('products.editor.titleNew'), group: 'commerce' as const }] : []),
    ...(pagesEnabled ? [{ title: t('search.newPage'), category: t('search.cat.quick'), path: '/pages/new', icon: 'add', desc: t('search.desc.newPage'), group: 'nav' as const }] : []),
    ...(newsEnabled ? [{ title: t('search.newArticle'), category: t('search.cat.quick'), path: '/news/new', icon: 'add', desc: t('search.desc.newArticle'), group: 'nav' as const }] : []),
    ...(mediaEnabled ? [{ title: t('nav.uploadMedia'), category: t('search.cat.quick'), path: '/media', icon: 'upload', desc: t('search.desc.upload'), group: 'nav' as const }] : []),
  ]);

  const collectionItems = $derived.by<SearchEntry[]>(() => {
    return schema.collections.map((col) => {
      const title = collectionLabel(col.id, col.plural || col.label || col.id, col.labels);
      return {
        title,
        category: t('search.cat.collections'),
        path: `/content/${col.id}`,
        icon: 'collection',
        desc: col.description || t('search.manage', { name: title }),
        group: 'collections',
      };
    });
  });

  const combinedItems = $derived.by<SearchEntry[]>(() => {
    const q = query.trim().toLowerCase();
    const all = [...baseNavItems, ...collectionItems, ...quickActions];
    const matched = !q
      ? all
      : all.filter((item) =>
          item.title.toLowerCase().includes(q) ||
          item.desc.toLowerCase().includes(q) ||
          item.category.toLowerCase().includes(q)
        );

    const live: SearchEntry[] = liveResults.map((r) => ({
      title: r.title,
      category: t('search.cat.content'),
      path: r.path,
      icon: r.icon,
      desc: r.subtitle,
      group: 'records',
    }));

    return [...matched, ...live];
  });

  const filterChips = $derived.by(() => {
    const chips: { id: SearchFilter; label: string; count: number }[] = [
      { id: 'all', label: t('search.filter.all'), count: combinedItems.length },
      { id: 'collections', label: t('search.filter.collections'), count: combinedItems.filter((i) => i.group === 'collections').length },
    ];
    if (commerceEnabled) {
      chips.push({ id: 'commerce', label: t('search.filter.commerce'), count: combinedItems.filter((i) => i.group === 'commerce').length });
    }
    chips.push({ id: 'settings', label: t('search.filter.settings'), count: combinedItems.filter((i) => i.group === 'settings').length });
    chips.push({ id: 'records', label: t('search.filter.records'), count: combinedItems.filter((i) => i.group === 'records').length });
    return chips;
  });

  const filteredItems = $derived(
    activeFilter === 'all' ? combinedItems : combinedItems.filter((item) => item.group === activeFilter)
  );

  // Debounced live content search
  let searchTimeout: any = null;
  $effect(() => {
    const q = query.trim();
    if (q.length >= 2) {
      clearTimeout(searchTimeout);
      searchTimeout = setTimeout(async () => {
        liveLoading = true;
        try {
          const results: Array<{ title: string; subtitle: string; path: string; icon: string }> = [];

          // Search commerce products & orders when enabled
          if (productsEnabled) {
            try {
              const prodRes = await api.get<ApiResponse<any[]>>(`/api/v1/admin/content/products?q=${encodeURIComponent(q)}&limit=5`);
              if (prodRes?.data && Array.isArray(prodRes.data)) {
                for (const p of prodRes.data) {
                  results.push({
                    title: p.name || p.slug || p.id,
                    subtitle: `${t('nav.products')} • /${p.slug || ''}`,
                    path: `/commerce/products/${p.id}`,
                    icon: 'collection',
                  });
                }
              }
            } catch {}
          }

          if (commerceEnabled) {

            try {
              const ordRes = await api.get<ApiResponse<any[]>>(`/api/v1/admin/commerce/orders?q=${encodeURIComponent(q)}&limit=5`);
              if (ordRes?.data && Array.isArray(ordRes.data)) {
                for (const o of ordRes.data) {
                  const label = o.order_number || `#${String(o.id || '').replace('order_', '').slice(0, 8).toUpperCase()}`;
                  results.push({
                    title: `${label}${o.guest_name ? ` — ${o.guest_name}` : ''}`,
                    subtitle: `${t('nav.orders')} • ${o.guest_email || o.payment_status || ''}`,
                    path: `/commerce?order=${encodeURIComponent(o.id)}`,
                    icon: 'collection',
                  });
                }
              }
            } catch {}
          }

          // Search pages
          if (pagesEnabled) {
            try {
              const pRes = await api.get<ApiResponse<any[]>>(`/api/v1/admin/pages?search=${encodeURIComponent(q)}&per_page=5`);
              if (pRes?.data && Array.isArray(pRes.data)) {
                for (const p of pRes.data) {
                  results.push({
                    title: p.title || p.slug || t('dashboard.table.untitledPage'),
                    subtitle: `${t('common.page')} • /${p.slug || ''}`,
                    path: `/pages/${p.id}`,
                    icon: 'pages',
                  });
                }
              }
            } catch {}
          }

          // Search news
          if (newsEnabled) {
            try {
              const nRes = await api.get<ApiResponse<any[]>>(`/api/v1/admin/news?search=${encodeURIComponent(q)}&per_page=5`);
              if (nRes?.data && Array.isArray(nRes.data)) {
                for (const n of nRes.data) {
                  results.push({
                    title: n.title || n.slug || t('search.untitledArticle'),
                    subtitle: `${t('search.article')} • ${n.published_at ? t('common.published') : t('common.draft')}`,
                    path: `/news/${n.id}`,
                    icon: 'news',
                  });
                }
              }
            } catch {}
          }

          // Search searchable content-type collections
          const searchableCols = schema.collections
            .filter((col) => col.source === 'content_type' && col.id !== 'products' && (col.fields ?? []).some((f) => f.searchable))
            .slice(0, 3);
          for (const col of searchableCols) {
            try {
              const colEp = col.api_path || `/api/v1/admin/content/${encodeURIComponent(col.id)}`;
              const cRes = await api.get<ApiResponse<Record<string, unknown>[]>>(`${colEp}?search=${encodeURIComponent(q)}&limit=4`);
              if (cRes?.data && Array.isArray(cRes.data)) {
                const colName = collectionLabel(col.id, col.plural || col.label || col.id, col.labels);
                for (const rec of cRes.data) {
                  results.push({
                    title: recordTitle(rec, col.title_field),
                    subtitle: colName,
                    path: `/content/${col.id}/${rec.id}`,
                    icon: 'collection',
                  });
                }
              }
            } catch {}
          }

          liveResults = results;
        } finally {
          liveLoading = false;
        }
      }, 250);
    } else {
      liveResults = [];
    }
  });

  $effect(() => {
    if (open) {
      activeIndex = 0;
      activeFilter = 'all';
      query = '';
      liveResults = [];
      tick().then(() => {
        searchInput?.focus();
      });
    }
  });

  function handleSelect(item: { path: string }) {
    if (item.path.startsWith('http') || item.path === '/admin/docs') {
      window.open('/admin/docs', '_blank');
    } else {
      router.navigate(item.path);
    }
    onclose();
  }

  function handleKeyDown(e: KeyboardEvent) {
    if (!open) return;

    if (e.key === 'Escape') {
      e.preventDefault();
      onclose();
      return;
    }

    if (e.key === 'ArrowDown') {
      e.preventDefault();
      activeIndex = (activeIndex + 1) % Math.max(1, filteredItems.length);
      return;
    }

    if (e.key === 'ArrowUp') {
      e.preventDefault();
      activeIndex = (activeIndex - 1 + filteredItems.length) % Math.max(1, filteredItems.length);
      return;
    }

    if (e.key === 'Enter') {
      e.preventDefault();
      const current = filteredItems[activeIndex];
      if (current) {
        handleSelect(current);
      }
    }
  }
</script>

<svelte:window onkeydown={handleKeyDown} />

{#if open}
  <div use:portal class="fixed inset-0 z-[55] flex items-start justify-center p-4 pt-16 sm:pt-24">
    <!-- Backdrop button -->
    <button
      type="button"
      class="fixed inset-0 bg-black/60 backdrop-blur-xs cursor-default transition-opacity border-0"
      onclick={onclose}
      aria-label={t('search.close')}
    ></button>

    <!-- Dialog Card -->
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('search.aria')}
      class="relative z-10 w-full max-w-xl rounded-xl border border-border bg-popover text-popover-foreground shadow-2xl overflow-hidden flex flex-col max-h-[75vh] animate-in zoom-in-95 duration-150"
    >
      <!-- Search Input Header -->
      <div class="flex items-center gap-3 px-4 border-b border-border bg-card/50">
        <svg class="size-4 text-muted-foreground shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="11" cy="11" r="8"></circle>
          <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
        </svg>
        <input
          bind:this={searchInput}
          bind:value={query}
          type="text"
          placeholder={t('search.placeholder')}
          class="flex-1 h-12 bg-transparent text-sm text-foreground placeholder:text-muted-foreground outline-hidden"
        />
        {#if liveLoading}
          <svg class="size-4 animate-spin text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M21 12a9 9 0 1 1-6.219-8.56"></path>
          </svg>
        {/if}
        <kbd class="px-1.5 py-0.5 text-[10px] font-mono bg-muted text-muted-foreground border border-border rounded">ESC</kbd>
      </div>

      <!-- Category Filter Chips -->
      <div
        class="flex items-center gap-1.5 px-4 py-2 border-b border-border/70 bg-muted/20 overflow-x-auto"
        role="tablist"
        aria-label={t('search.aria')}
      >
        {#each filterChips as chip (chip.id)}
          <button
            type="button"
            role="tab"
            aria-selected={activeFilter === chip.id}
            data-testid={`search-chip-${chip.id}`}
            onclick={() => {
              activeFilter = chip.id;
              activeIndex = 0;
            }}
            class="inline-flex items-center gap-1.5 h-6 px-2.5 rounded-full text-[11px] font-medium whitespace-nowrap transition-colors cursor-pointer {activeFilter === chip.id
              ? 'bg-primary text-primary-foreground shadow-xs'
              : 'bg-background text-muted-foreground border border-border hover:text-foreground hover:bg-accent'}"
          >
            <span>{chip.label}</span>
            <span class="font-mono text-[10px] opacity-75 tabular-nums">{chip.count}</span>
          </button>
        {/each}
      </div>

      <!-- Results List -->
      <div class="flex-1 overflow-y-auto p-2 divide-y divide-border/40 space-y-1">
        {#if filteredItems.length === 0}
          <div class="py-12 text-center text-sm text-muted-foreground">
            {t('search.noResults', { query })}
          </div>
        {:else}
          {#each filteredItems as item, idx}
            <button
              type="button"
              onclick={() => handleSelect(item)}
              onmouseenter={() => (activeIndex = idx)}
              class="w-full flex items-center justify-between gap-3 px-3 py-2.5 rounded-lg text-left text-sm transition-colors cursor-pointer {idx === activeIndex ? 'bg-accent text-accent-foreground' : 'text-foreground hover:bg-accent/60'}"
            >
              <div class="flex items-center gap-3 min-w-0">
                <div class="size-7 rounded-md bg-muted/60 flex items-center justify-center text-muted-foreground shrink-0">
                  {#if item.icon === 'dashboard'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="7" height="9" rx="1"></rect><rect x="14" y="3" width="7" height="5" rx="1"></rect><rect x="14" y="12" width="7" height="9" rx="1"></rect><rect x="3" y="16" width="7" height="5" rx="1"></rect></svg>
                  {:else if item.icon === 'pages'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"></path><polyline points="14 2 14 8 20 8"></polyline></svg>
                  {:else if item.icon === 'news'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M4 22h16a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2H8a2 2 0 0 0-2 2v16a2 2 0 0 1-2 2Zm0 0a2 2 0 0 1-2-2v-9c0-1.1.9-2 2-2h2"></path></svg>
                  {:else if item.icon === 'media'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="18" height="18" rx="2" ry="2"></rect><circle cx="8.5" cy="8.5" r="1.5"></circle><polyline points="21 15 16 10 5 21"></polyline></svg>
                  {:else if item.icon === 'members'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"></path><circle cx="9" cy="7" r="4"></circle><path d="M23 21v-2a4 4 0 0 0-3-3.87"></path><path d="M16 3.13a4 4 0 0 1 0 7.75"></path></svg>
                  {:else if item.icon === 'site'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="3"></circle><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"></path></svg>
                  {:else if item.icon === 'users'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"></path><circle cx="9" cy="7" r="4"></circle><line x1="19" y1="8" x2="19" y2="14"></line><line x1="22" y1="11" x2="16" y2="11"></line></svg>
                  {:else if item.icon === 'system'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="22 12 18 12 15 21 9 3 6 12 2 12"></polyline></svg>
                  {:else if item.icon === 'account'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"></path><circle cx="12" cy="7" r="4"></circle></svg>
                  {:else if item.icon === 'docs'}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z"></path><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z"></path></svg>
                  {:else if item.icon === 'add'}
                    <svg class="size-4 text-primary" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="10"></circle><line x1="12" y1="8" x2="12" y2="16"></line><line x1="8" y1="12" x2="16" y2="12"></line></svg>
                  {:else}
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M4 6h16M4 12h16M4 18h16"></path></svg>
                  {/if}
                </div>
                <div class="grid text-left leading-tight min-w-0">
                  <span class="font-medium truncate">{item.title}</span>
                  <span class="text-xs text-muted-foreground truncate">{item.desc}</span>
                </div>
              </div>
              <span class="text-[10px] font-mono uppercase px-2 py-0.5 rounded bg-muted/60 text-muted-foreground border border-border/50 shrink-0">
                {item.category}
              </span>
            </button>
          {/each}
        {/if}
      </div>

      <!-- Footer Guide -->
      <div class="px-4 py-2 border-t border-border bg-card/40 flex items-center justify-between text-[11px] text-muted-foreground">
        <div class="flex items-center gap-3">
          <span class="flex items-center gap-1"><kbd class="font-mono bg-muted px-1.5 py-0.5 rounded border border-border">↑</kbd><kbd class="font-mono bg-muted px-1.5 py-0.5 rounded border border-border">↓</kbd> {t('search.hintNavigate')}</span>
          <span class="flex items-center gap-1"><kbd class="font-mono bg-muted px-1.5 py-0.5 rounded border border-border">Enter</kbd> {t('search.hintSelect')}</span>
          <span class="flex items-center gap-1"><kbd class="font-mono bg-muted px-1.5 py-0.5 rounded border border-border">Esc</kbd> {t('search.hintClose')}</span>
        </div>
        <span class="font-mono">{t('search.results', { count: filteredItems.length })}</span>
      </div>
    </div>
  </div>
{/if}
