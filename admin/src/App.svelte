<script lang="ts">
  import { onMount } from 'svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { router } from '$lib/router.svelte';
  import AppLayout from '$lib/components/shell/AppLayout.svelte';
  import LoginView from './routes/login/LoginView.svelte';
  import SetupView from './routes/setup/SetupView.svelte';
  import SetPasswordView from './routes/account/SetPasswordView.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import AppErrorScreen from '$lib/components/shell/AppErrorScreen.svelte';
  import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
  import { confirmDialogState, resolveConfirm } from '$lib/confirm';
  import LazyView from '$lib/components/shell/LazyView.svelte';
  import RemoteExtensionHost from '$lib/components/shell/RemoteExtensionHost.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { theme } from '$lib/stores/theme.svelte';
  import { sidebar } from '$lib/stores/sidebar.svelte';
  import { matchExtensionPath, matchExtensionRoute } from '$lib/extensions/registry';

  // Each route view ships in its own chunk, downloaded only when visited —
  // keeps the app shell small (the Pages/News editors pull in TipTap).
  const loadDashboardView = () => import('./routes/dashboard/DashboardView.svelte');
  const loadMyWeekView = () => import('./routes/myweek/MyWeekView.svelte');
  const loadDeclarativeDashboardView = () => import('./routes/dashboards/DeclarativeDashboardView.svelte');
  const loadGenericListView = () => import('$lib/schema/GenericListView.svelte');
  const loadGenericFormView = () => import('$lib/schema/GenericFormView.svelte');
  const loadMediaView = () => import('./routes/media/MediaView.svelte');
  const loadNewsListView = () => import('./routes/news/NewsListView.svelte');
  const loadNewsEditorView = () => import('./routes/news/NewsEditorView.svelte');
  const loadPagesListView = () => import('./routes/pages/PagesListView.svelte');
  const loadPageEditorView = () => import('./routes/pages/PageEditorView.svelte');
  const loadMembersView = () => import('./routes/members/MembersView.svelte');
  const loadCommerceOrdersView = () => import('./routes/commerce/CommerceOrdersView.svelte');
  const loadCommerceProductsView = () => import('./routes/commerce/ProductsView.svelte');
  const loadCommerceProductEditorView = () => import('./routes/commerce/ProductEditorView.svelte');
  const loadUsersView = () => import('./routes/users/UsersView.svelte');
  const loadRolesView = () => import('./routes/roles/RolesView.svelte');
  const loadSiteView = () => import('./routes/site/SiteView.svelte');
  const loadAuditView = () => import('./routes/audit/AuditView.svelte');
  const loadSystemView = () => import('./routes/system/SystemView.svelte');
  const loadAccountView = () => import('./routes/account/AccountView.svelte');
  const loadWorkflowsView = () => import('./routes/workflows/WorkflowsView.svelte');
  const loadApprovalsView = () => import('./routes/approvals/ApprovalsView.svelte');
  const loadLedgerView = () => import('./routes/ledger/LedgerView.svelte');
  const loadAiAccessView = () => import('./routes/aiaccess/AiAccessView.svelte');
  const loadContentTypesView = () => import('./routes/contenttypes/ContentTypesView.svelte');
  // Hosted-platform screens are optional extensions; without them the globs are empty
  // and those routes fall through to the generic module screen.
  const cloudViews = import.meta.glob<{ default: unknown }>('./routes/{orchestrator,console,subscription}/*View.svelte');
  const cloudLoader = (name: string) => cloudViews[`./routes/${name}/${name[0].toUpperCase()}${name.slice(1)}View.svelte`];
  const loadOrchestratorView = cloudLoader('orchestrator');
  const loadConsoleView = cloudLoader('console');
  const loadSubscriptionView = cloudLoader('subscription');

  import { i18n, isLocale } from '$lib/i18n/index.svelte';
  import { applyAdminTheme, applyBrandColor, applyBrandFavicon } from '$lib/branding';
  import { brandingStore } from '$lib/stores/branding.svelte';

  let initializing = $state(true);
  let fatalError = $state<{ message: string; code?: string; requestId?: string; status?: number } | null>(null);

  if (brandingStore.defaultLocale && isLocale(brandingStore.defaultLocale)) {
    i18n.setProjectDefault(brandingStore.defaultLocale);
  }
  // Pages a person reaches from an e-mail or one-time link before they have a session.
  const publicPaths = ['/login', '/setup', '/reset-password', '/accept-invite'];
  const isPublicPath = (p: string) => publicPaths.some((x) => p === x || p.startsWith(`${x}?`));

  onMount(async () => {
    void brandingStore.load();
    try {
      const isAuthed = await auth.checkAuth();
      if (isAuthed) {
        await schema.loadSchema();
        const isConsole = schema.platform && typeof window !== 'undefined' && (window.location.hostname.startsWith('console.'));
        const p = router.path;
        const isPlatformRoute = p === '/console' || p.startsWith('/console/') ||
                                p === '/orchestrator' || p.startsWith('/orchestrator/') ||
                                p === '/subscription' || p.startsWith('/subscription/');
        const appDefaultRoute = !isConsole ? schema.appShell?.default_route : undefined;
        if (router.path === '/login' || (isConsole && (router.path === '/' || router.path === '/dashboard'))) {
          router.navigate(isConsole ? '/console' : (appDefaultRoute || '/dashboard'));
        } else if (appDefaultRoute && (router.path === '/' || router.path === '/dashboard' || router.path === '/admin' || router.path === '/admin/')) {
          router.navigate(appDefaultRoute);
        } else if (isPlatformRoute && !schema.platform) {
          router.navigate(appDefaultRoute || '/dashboard');
        }
      } else {
        if (!isPublicPath(router.path)) {
          router.navigate('/login');
        }
      }
    } catch (err: any) {
      if (!isPublicPath(router.path)) {
        fatalError = {
          message: err?.message || t('error.initFailed'),
          code: err?.code || (err?.status ? `HTTP_${err.status}` : undefined),
          requestId: err?.requestId || err?.request_id || undefined,
          status: err?.status,
        };
      }
    } finally {
      initializing = false;
    }
  });

  // Pick the admin language: the user's own choice, else the project default.
  $effect(() => {
    if (auth.user && schema.schema) {
      i18n.init(auth.user.id, schema.schema.locales?.admin_default ?? null);
    }
  });

  // Before sign-in there is no user choice yet: the sign-in page follows the project default.
  $effect(() => {
    const fallback = brandingStore.defaultLocale;
    if (!auth.user && fallback && isLocale(fallback)) i18n.setProjectDefault(fallback);
  });

  $effect(() => {
    const branding = brandingStore.branding ?? schema.schema?.branding;
    applyBrandColor(branding?.color);
    applyBrandFavicon(branding?.favicon_url);
    applyAdminTheme(branding?.theme);
    theme.setForcedLight(Boolean(branding?.theme?.force_light));
    sidebar.applyPresetDefault(branding?.theme?.preset);
    const name = branding?.name;
    if (name) document.title = name;
  });

  $effect(() => {
    if (auth.isAuthenticated && schema.schema && !schema.isLoading) {
      const defRoute = schema.appShell?.default_route;
      if (defRoute && (router.path === '/' || router.path === '/dashboard') && defRoute !== '/dashboard') {
        router.navigate(defRoute);
      }
    }
  });

  $effect(() => {
    if (auth.isAuthenticated && !schema.schema && !schema.isLoading) {
      schema.loadSchema();
    }
  });

  // Redirect to /dashboard if accessing platform-only routes without platform mode
  $effect(() => {
    if (auth.isAuthenticated && schema.schema && !schema.isLoading) {
      const p = router.path;
      const isPlatformRoute = p === '/console' || p.startsWith('/console/') ||
                              p === '/orchestrator' || p.startsWith('/orchestrator/') ||
                              p === '/subscription' || p.startsWith('/subscription/');
      if (isPlatformRoute && !schema.platform) {
        router.navigate('/dashboard');
      }
    }
  });

  const matchedLocalExtension = $derived(
    matchExtensionRoute(router.path, auth.user?.role, (perm) => auth.hasPermission(perm)),
  );

  const matchedRemoteExtension = $derived.by(() => {
    const p = router.path;
    for (const ext of schema.appShell?.extensions || []) {
      for (const r of ext.routes || []) {
        const params = matchExtensionPath(r.path, p);
        if (params !== null) {
          return { ext, route: r, params };
        }
      }
    }
    return null;
  });

  const routeInfo = $derived.by(() => {
    const p = router.path;
    const isPlatformRoute = p === '/console' || p.startsWith('/console/') ||
                            p === '/orchestrator' || p.startsWith('/orchestrator/') ||
                            p === '/subscription' || p.startsWith('/subscription/');
    if (isPlatformRoute && !schema.platform) {
      return { view: 'dashboard' };
    }
    if (p === '/' || p === '/dashboard' || p === '/admin' || p === '/admin/' || p === '') {
      return { view: 'dashboard' };
    }
    if (p.startsWith('/dashboards/')) {
      const parts = p.split('/');
      const dashId = parts[2];
      if (dashId) {
        return { view: 'declarative-dashboard', id: dashId };
      }
    }
    if (p === '/login') {
      return { view: 'login' };
    }
    if (p.startsWith('/content/')) {
      const parts = p.split('/');
      const type = parts[2];
      const actionOrId = parts[3];
      const col = schema.getCollection(type);
      if (col?.type === 'global') {
        return { view: 'singleton-form', type };
      }
      if (actionOrId === 'new') {
        return { view: 'form', type, id: 'new' };
      }
      if (actionOrId) {
        return { view: 'form', type, id: actionOrId };
      }
      return { view: 'list', type };
    }
    if (p.startsWith('/news')) {
      const parts = p.split('/');
      const actionOrId = parts[2];
      if (actionOrId === 'new') {
        return { view: 'news-editor', id: 'new' };
      }
      if (actionOrId) {
        return { view: 'news-editor', id: actionOrId };
      }
      return { view: 'news-list' };
    }
    if (p.startsWith('/pages')) {
      const parts = p.split('/');
      const actionOrId = parts[2];
      if (actionOrId === 'new') {
        return { view: 'page-editor', id: 'new' };
      }
      if (actionOrId) {
        return { view: 'page-editor', id: actionOrId };
      }
      return { view: 'pages-list' };
    }
    if (p.startsWith('/commerce/discount-codes')) {
      return { view: 'custom', module: 'commerce-discount-codes' };
    }
    if (p.startsWith('/commerce/refunds-required')) {
      return { view: 'custom', module: 'commerce-refunds-required' };
    }
    if (p.startsWith('/commerce/stock')) {
      return { view: 'custom', module: 'commerce-stock' };
    }
    if (p.startsWith('/commerce/products')) {
      const parts = p.split('/');
      const actionOrId = parts[3];
      if (actionOrId) {
        return { view: 'custom', module: 'commerce-product-editor', id: actionOrId };
      }
      return { view: 'custom', module: 'commerce-products' };
    }
    if (p === '/commerce/categories' || p.startsWith('/commerce/categories/')) {
      // Categories is an ordinary content type in the commerce preset. The old
      // module placeholder highlighted Orders and rendered an empty panel.
      if (schema.getCollection('categories')) {
        return { view: 'list', type: 'categories' };
      }
      return { view: 'commerce-categories-missing' };
    }
    if (p.startsWith('/workflows/')) {
      const parts = p.split('/');
      const wfId = parts[2];
      if (wfId) {
        return { view: 'custom', module: 'workflows', workflowId: decodeURIComponent(wfId) };
      }
    }
    if (p.startsWith('/content-types')) {
      const parts = p.split('/');
      const action = parts[2];
      return { view: 'content-types', mode: action === 'new' ? 'new' : 'list' };
    }
    return { view: 'custom', module: p.replace(/^\//, '') };
  });
</script>

{#if initializing}
  <PageSpinner fullscreen />
{:else if fatalError}
  <AppErrorScreen error={fatalError} onretry={() => window.location.reload()} />
{:else if router.path.startsWith('/setup')}
  <SetupView />
{:else if router.path.startsWith('/reset-password')}
  <SetPasswordView mode="reset" />
{:else if router.path.startsWith('/accept-invite')}
  <SetPasswordView mode="invite" />
{:else if !auth.isAuthenticated}
  <LoginView />
{:else}
  <AppLayout>
    <div class="animate-fade-in w-full">
      {#if routeInfo.view === 'dashboard'}
        <LazyView load={loadDashboardView} />
      {:else if routeInfo.view === 'declarative-dashboard'}
        <LazyView load={loadDeclarativeDashboardView} props={{ id: routeInfo.id }} />
      {:else if routeInfo.view === 'list'}
        <LazyView load={loadGenericListView} props={{ type: routeInfo.type }} />
      {:else if routeInfo.view === 'form'}
        {#key `${routeInfo.type ?? ''}:${routeInfo.id ?? ''}`}
          <LazyView load={loadGenericFormView} props={{ type: routeInfo.type, id: routeInfo.id }} />
        {/key}
      {:else if routeInfo.view === 'singleton-form'}
        {#key routeInfo.type ?? ''}
          <LazyView load={loadGenericFormView} props={{ type: routeInfo.type, singleton: true }} />
        {/key}
      {:else if routeInfo.view === 'news-list'}
        <LazyView load={loadNewsListView} />
      {:else if routeInfo.view === 'news-editor'}
        <LazyView load={loadNewsEditorView} props={{ id: routeInfo.id }} />
      {:else if routeInfo.view === 'pages-list'}
        <LazyView load={loadPagesListView} />
      {:else if routeInfo.view === 'page-editor'}
        <LazyView load={loadPageEditorView} props={{ id: routeInfo.id }} />
      {:else if routeInfo.module === 'media'}
        <LazyView load={loadMediaView} />
      {:else if routeInfo.module === 'members'}
        <LazyView load={loadMembersView} />
      {:else if routeInfo.module === 'commerce'}
        <LazyView load={loadCommerceOrdersView} />
      {:else if routeInfo.module === 'commerce-products'}
        <LazyView load={loadCommerceProductsView} />
      {:else if routeInfo.module === 'commerce-product-editor'}
        <LazyView load={loadCommerceProductEditorView} props={{ id: routeInfo.id }} />
      {:else if routeInfo.module === 'commerce-discount-codes'}
        <LazyView load={() => import('./routes/commerce/DiscountCodesView.svelte')} />
      {:else if routeInfo.module === 'commerce-refunds-required'}
        <LazyView load={() => import('./routes/commerce/RefundRequiredView.svelte')} />
      {:else if routeInfo.module === 'commerce-stock'}
        <LazyView load={() => import('./routes/commerce/StockView.svelte')} />
      {:else if routeInfo.view === 'commerce-categories-missing'}
        <div class="p-8 max-w-2xl mx-auto rounded-xl border border-border bg-card text-card-foreground text-center space-y-3 shadow-xs">
          <h3 class="text-lg font-semibold">{t('common.categories')}</h3>
          <p class="text-sm text-muted-foreground">{t('app.moduleNotFound')}</p>
        </div>
      {:else if routeInfo.module === 'users'}
        <LazyView load={loadUsersView} />
      {:else if routeInfo.module === 'roles'}
        <LazyView load={loadRolesView} />
      {:else if routeInfo.module === 'site'}
        <LazyView load={loadSiteView} />
      {:else if routeInfo.module === 'audit'}
        <LazyView load={loadAuditView} />
      {:else if routeInfo.module === 'system'}
        <LazyView load={loadSystemView} />
      {:else if routeInfo.module === 'account'}
        <LazyView load={loadAccountView} />
      {:else if routeInfo.module === 'my-week'}
        <LazyView load={loadMyWeekView} />
      {:else if routeInfo.module === 'workflows'}
        <LazyView load={loadWorkflowsView} props={{ workflowId: routeInfo.workflowId }} />
      {:else if routeInfo.module === 'approvals'}
        <LazyView load={loadApprovalsView} />
      {:else if routeInfo.module === 'ledger'}
        <LazyView load={loadLedgerView} />
      {:else if routeInfo.module === 'ai-access'}
        <LazyView load={loadAiAccessView} />
      {:else if loadSubscriptionView && (routeInfo.module === 'subscription' || routeInfo.module === 'billing')}
        <LazyView load={loadSubscriptionView} />
      {:else if loadConsoleView && (routeInfo.module === 'console' || routeInfo.module === 'superadmin')}
        <LazyView load={loadConsoleView} />
      {:else if loadOrchestratorView && routeInfo.module === 'orchestrator'}
        <LazyView load={loadOrchestratorView} />
      {:else if routeInfo.module === 'content-types' || routeInfo.view === 'content-types'}
        <LazyView load={loadContentTypesView} props={{ mode: routeInfo.mode }} />
      {:else if matchedLocalExtension}
        <LazyView
          load={matchedLocalExtension.loader}
          withExtensionContext={true}
          props={{
            params: matchedLocalExtension.params,
            routePath: matchedLocalExtension.route.path,
          }}
        />
      {:else if matchedRemoteExtension}
        <RemoteExtensionHost
          url={matchedRemoteExtension.route.entry}
          routePath={matchedRemoteExtension.route.path}
          params={matchedRemoteExtension.params}
        />
      {:else}
        <!-- Module screen fallback (renders generic collection if schema matches or info panel) -->
        {#if schema.getCollection(routeInfo.module || '')?.type === 'global'}
          <LazyView load={loadGenericFormView} props={{ type: routeInfo.module, singleton: true }} />
        {:else if schema.getCollection(routeInfo.module || '')}
          <LazyView load={loadGenericListView} props={{ type: routeInfo.module }} />
        {:else}
          <div class="p-8 max-w-2xl mx-auto rounded-xl border border-border bg-card text-card-foreground text-center space-y-3 shadow-xs">
            <h3 class="text-lg font-semibold capitalize">{routeInfo.module}</h3>
            <p class="text-sm text-muted-foreground">
              {t('app.modulePlaceholder')}
            </p>
          </div>
        {/if}
      {/if}
    </div>
  </AppLayout>

  <!-- Global Navigation Guard Dialog for Unsaved Changes -->
  <ConfirmDialog
    open={router.showUnsavedModal}
    title={t('error.unsavedTitle')}
    description={router.dirtyMessage || t('error.unsavedDefault')}
    confirmLabel={t('error.leaveAnyway')}
    cancelLabel={t('error.stayAndEdit')}
    variant="destructive"
    onconfirm={() => router.confirmLeave()}
    oncancel={() => router.cancelLeave()}
  />

  <!-- Global Programmatic Confirm Dialog (Accessible from anywhere via confirmAction) -->
  <ConfirmDialog
    open={$confirmDialogState.open}
    title={$confirmDialogState.title}
    description={$confirmDialogState.description}
    confirmLabel={$confirmDialogState.confirmLabel}
    cancelLabel={$confirmDialogState.cancelLabel}
    variant={$confirmDialogState.variant || 'destructive'}
    requireText={$confirmDialogState.requireText}
    loading={$confirmDialogState.loading}
    onconfirm={() => resolveConfirm(true)}
    oncancel={() => resolveConfirm(false)}
  />
{/if}
