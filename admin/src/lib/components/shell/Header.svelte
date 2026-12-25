<script lang="ts">
  import { i18n, t } from '$lib/i18n/index.svelte';
  import { confirmAction } from '$lib/confirm';
  import { collectionLabel } from '$lib/i18n/labels';
  import { router } from '$lib/router.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { sidebar } from '$lib/stores/sidebar.svelte';
  import { theme } from '$lib/stores/theme.svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import { matchExtensionPath, matchExtensionRoute } from '$lib/extensions/registry';
  import SearchCommandModal from '$lib/components/shell/SearchCommandModal.svelte';
  import NotificationPopover from '$lib/components/shell/NotificationPopover.svelte';
  import SidebarWidgets from '$lib/components/shell/SidebarWidgets.svelte';

  const path = $derived(router.path);
  const isDemoMode = import.meta.env.VITE_DEMO_MODE === 'true';
  let showSearchModal = $state(false);
  let showDemoMenu = $state(false);
  let demoMenuEl = $state<HTMLDivElement | null>(null);

  async function handleResetDemo() {
    showDemoMenu = false;
    const ok = await confirmAction({
      title: t('demo.confirmResetTitle'),
      description: t('demo.confirmResetDesc'),
      confirmLabel: t('demo.resetData'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    const { resetDemoState } = await import('$lib/demo/mockApi');
    resetDemoState();
  }

  const pageTitle = $derived.by(() => {
    if (path === '/' || path === '/dashboard' || path === '/admin' || path === '/admin/' || path === '') {
      return t('nav.dashboard');
    }
    if (path.startsWith('/my-week')) return t('nav.myWeek');
    if (path.startsWith('/content/')) {
      const parts = path.split('/');
      const type = parts[2];
      const collection = schema.getCollection(type);
      const name = collection
        ? collectionLabel(collection.id, collection.label || collection.plural || type, collection.labels)
        : type;
      if (parts[3] === 'new') return t('title.newItem', { name });
      if (parts[3]) return t('title.editItem', { name });
      return collection
        ? collectionLabel(collection.id, collection.plural || collection.label || type, collection.labels)
        : name;
    }
    if (path.startsWith('/dashboards/')) {
      const id = path.split('/')[2];
      const dash = schema.appShell?.dashboards?.find((item) => item.id === id);
      if (dash) return dash.titles?.[i18n.locale] || dash.title;
    }
    if (path.startsWith('/pages/new')) return t('nav.newPage');
    if (path.startsWith('/pages/')) return t('title.editPage');
    if (path.startsWith('/pages')) return t('nav.pages');
    if (path.startsWith('/news/new')) return t('nav.newArticle');
    if (path.startsWith('/news/')) return t('title.editArticle');
    if (path.startsWith('/news')) return t('nav.news');
    if (path.startsWith('/media')) return t('nav.media');
    if (path.startsWith('/members')) return t('nav.members');
    if (path.startsWith('/commerce/categories')) return t('nav.categories');
    if (path.startsWith('/commerce/products/new')) return t('products.new');
    if (path.startsWith('/commerce/products')) return t('products.title');
    if (path.startsWith('/commerce/stock')) return t('stock.title');
    if (path.startsWith('/commerce/refunds-required')) return t('nav.refundsRequired');
    if (path.startsWith('/commerce/discount-codes')) return t('nav.discountCodes');
    if (path.startsWith('/commerce')) return t('nav.orders');
    if (path.startsWith('/site')) return t('title.siteSettings');
    if (path.startsWith('/approvals')) return t('nav.approvals');
    if (path.startsWith('/ledger')) return t('nav.ledger');
    if (path.startsWith('/workflows')) return t('nav.workflows');
    if (path.startsWith('/ai-access')) return t('nav.aiAccess');
    if (path.startsWith('/users')) return t('title.users');
    if (path.startsWith('/roles')) return t('nav.roles');
    if (path.startsWith('/account')) return t('title.account');
    if (path.startsWith('/audit')) return t('title.audit');
    if (path.startsWith('/system')) return t('nav.telemetry');
    if (path.startsWith('/content-types')) return t('ct.title');
    if (path.startsWith('/console') || path.startsWith('/orchestrator')) return t('nav.console');

    const localExt = matchExtensionRoute(path, auth.user?.role, (perm) => auth.hasPermission(perm));
    if (localExt?.route.title) return localExt.route.title;

    for (const ext of schema.appShell?.extensions || []) {
      for (const r of ext.routes || []) {
        if (r.title && matchExtensionPath(r.path, path) !== null) return r.title;
      }
    }
    for (const grp of schema.appShell?.sidebar_groups || []) {
      for (const item of grp.items || []) {
        if (matchExtensionPath(item.path, path) !== null) return item.label;
      }
    }
    return t('nav.documents');
  });

  function handleToggleSidebar() {
    if (window.innerWidth < 768) {
      sidebar.toggleMobile();
    } else {
      sidebar.toggle();
    }
  }
</script>

<svelte:window
  onkeydown={(e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      showSearchModal = true;
    } else if (e.key === 'Escape' && showDemoMenu) {
      showDemoMenu = false;
    }
  }}
  onclick={(e) => {
    if (showDemoMenu && demoMenuEl && !demoMenuEl.contains(e.target as Node)) {
      showDemoMenu = false;
    }
  }}
/>

<header class="relative z-30 flex h-14 shrink-0 items-center gap-2 border-b border-border/70 bg-background/85 backdrop-blur-xs">
  <div class="flex w-full items-center justify-between gap-2 px-3 sm:px-4 lg:px-6">
    <!-- Left: SidebarTrigger, Vertical Separator, Page Title -->
    <div class="flex flex-1 items-center min-w-0">
      <button
        type="button"
        onclick={handleToggleSidebar}
        class="-ml-1 flex size-8 items-center justify-center rounded-md hover:bg-accent text-muted-foreground hover:text-foreground transition-colors duration-150 cursor-pointer"
        title={t('header.toggleSidebar')}
        aria-label={t('header.toggleSidebar')}
      >
        <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
          <rect width="18" height="18" x="3" y="3" rx="2"></rect>
          <path d="M9 3v18"></path>
        </svg>
      </button>

      <div class="mx-2 h-4 w-px bg-border"></div>

      <h1 class="text-sm sm:text-base font-medium leading-tight text-foreground truncate">{pageTitle}</h1>
    </div>

    <!-- Right: Search, Live site, Status Indicator -->
    <div class="flex shrink-0 items-center gap-1.5 sm:gap-2">
      <!-- Search button (desktop) -->
      <button
        type="button"
        onclick={() => (showSearchModal = true)}
        class="hidden sm:flex items-center gap-2 h-8 w-44 lg:w-60 rounded-full bg-card border border-border/80 px-3 text-xs text-muted-foreground shadow-2xs hover:border-foreground/20 hover:text-foreground transition-all duration-150 cursor-pointer"
        title={t('header.searchTip')}
      >
        <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="11" cy="11" r="8"></circle>
          <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
        </svg>
        <span class="truncate flex-1 text-left">{t('header.search')}</span>
        <kbd class="px-1.5 py-0.5 text-[10px] font-mono bg-muted/70 text-muted-foreground border border-border/80 rounded-full">Ctrl K</kbd>
      </button>

      <!-- Search button (mobile) -->
      <button
        type="button"
        onclick={() => (showSearchModal = true)}
        class="flex sm:hidden size-8 items-center justify-center rounded-full border border-border/80 bg-card shadow-2xs hover:bg-accent text-muted-foreground hover:text-foreground transition-all duration-150 cursor-pointer"
        title={t('header.quickSearch')}
        aria-label={t('header.quickSearch')}
      >
        <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
          <circle cx="11" cy="11" r="8"></circle>
          <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
        </svg>
      </button>

      {#if isDemoMode}
        <div class="relative shrink-0" bind:this={demoMenuEl}>
          <button
            type="button"
            onclick={() => (showDemoMenu = !showDemoMenu)}
            aria-expanded={showDemoMenu}
            aria-haspopup="dialog"
            title={t('demo.liveBadge')}
            aria-label={t('demo.liveBadge')}
            class="inline-flex h-8 w-8 sm:w-auto items-center justify-center sm:gap-1.5 rounded-full border border-border/80 bg-card sm:px-2.5 text-xs font-medium text-foreground shadow-2xs hover:bg-accent/70 transition-all duration-150 cursor-pointer"
          >
            <span class="size-1.5 shrink-0 rounded-full bg-emerald-500 shadow-[0_0_6px_rgba(16,185,129,0.65)]" aria-hidden="true"></span>
            <span class="hidden sm:inline">{t('demo.pill')}</span>
          </button>

          {#if showDemoMenu}
            <div
              role="dialog"
              aria-label={t('demo.liveBadge')}
              class="absolute right-0 top-full mt-2 z-50 w-72 max-w-[calc(100vw-1.5rem)] rounded-2xl border border-border/80 bg-popover p-3.5 text-popover-foreground shadow-xl space-y-3"
            >
              <div class="flex items-center gap-2 text-xs font-semibold text-foreground">
                <span class="size-2 shrink-0 rounded-full bg-emerald-500 shadow-[0_0_6px_rgba(16,185,129,0.65)]" aria-hidden="true"></span>
                <span>{t('demo.liveBadge')}</span>
              </div>
              <p class="text-xs leading-relaxed text-muted-foreground">
                {t('demo.runningInBrowser')} <code class="rounded bg-muted px-1 py-0.5 font-mono text-[11px] text-foreground">localStorage</code> {t('demo.noDatabase')}
              </p>
              <div class="flex items-center justify-between gap-2 pt-1 border-t border-border/60">
                <a
                  href="/"
                  class="text-xs font-medium text-muted-foreground hover:text-foreground underline underline-offset-2 whitespace-nowrap"
                >
                  {t('demo.backToSite')}
                </a>
                <button
                  type="button"
                  onclick={handleResetDemo}
                  class="inline-flex h-7 items-center rounded-full border border-border/80 bg-muted/60 px-2.5 text-[11px] font-medium text-foreground hover:bg-accent cursor-pointer whitespace-nowrap"
                >
                  {t('demo.resetData')}
                </button>
              </div>
            </div>
          {/if}
        </div>
      {/if}

      {#if schema.siteUrl}
      <a
        href={schema.siteUrl}
        target="_blank"
        rel="noopener noreferrer"
        title={t('header.live')}
        aria-label={t('header.live')}
        class="inline-flex items-center justify-center gap-1.5 text-xs font-medium text-muted-foreground hover:text-foreground h-8 w-8 sm:w-auto sm:px-3 rounded-full border border-border/80 bg-card hover:bg-accent/70 transition-all duration-150 shadow-2xs"
      >
        <span class="hidden sm:inline">{t('header.live')}</span>
        <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
          <path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"></path>
          <polyline points="15 3 21 3 21 9"></polyline>
          <line x1="10" y1="14" x2="21" y2="3"></line>
        </svg>
      </a>
      {/if}

      <!-- Header Extension / Queue Widgets -->
      <SidebarWidgets slot="header-right" />

      <!-- Notifications Popover -->
      <NotificationPopover />

      <!-- Theme Toggle Button -->
      {#if !theme.forcedLight}
      <button
        type="button"
        onclick={() => theme.toggle()}
        class="flex size-8 items-center justify-center rounded-full border border-border/80 bg-card hover:bg-accent/70 text-muted-foreground hover:text-foreground transition-all duration-150 cursor-pointer shadow-2xs"
        title={theme.isDark ? t('header.toLight') : t('header.toDark')}
        aria-label={t('header.toggleTheme')}
      >
        {#if theme.isDark}
          <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
            <circle cx="12" cy="12" r="4"></circle>
            <path d="M12 2v2"></path>
            <path d="M12 20v2"></path>
            <path d="m4.93 4.93 1.41 1.41"></path>
            <path d="m17.66 17.66 1.41 1.41"></path>
            <path d="M2 12h2"></path>
            <path d="M20 12h2"></path>
            <path d="m6.34 17.66-1.41 1.41"></path>
            <path d="m19.07 4.93-1.41 1.41"></path>
          </svg>
        {:else}
          <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
            <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"></path>
          </svg>
        {/if}
      </button>
      {/if}
    </div>
  </div>
</header>

<SearchCommandModal bind:open={showSearchModal} onclose={() => (showSearchModal = false)} />
