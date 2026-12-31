<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { confirmAction } from '$lib/confirm';
  import { dashboardTabLabel, type DashboardTabConfig } from '$lib/stores/dashboardLayout.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';

  interface Props {
    tabs: DashboardTabConfig[];
    activeTabId: string;
    editMode: boolean;
    onSelectTab: (id: string) => void;
    onAddTab: (name: string) => void;
    onRenameTab: (id: string, name: string) => void;
    onDuplicateTab: (id: string) => void;
    onDeleteTab: (id: string) => void;
    onResetAll: () => void;
    onToggleEdit: () => void;
    onOpenAddCard: () => void;
  }

  let {
    tabs,
    activeTabId,
    editMode,
    onSelectTab,
    onAddTab,
    onRenameTab,
    onDuplicateTab,
    onDeleteTab,
    onResetAll,
    onToggleEdit,
    onOpenAddCard,
  }: Props = $props();

  let menuOpenTabId = $state<string | null>(null);
  let menuPos = $state({ left: 0, top: 0 });
  let menuTriggerEl: HTMLElement | null = null;
  let menuEl = $state<HTMLDivElement | null>(null);
  let creatingTab = $state(false);
  let newTabName = $state('');
  let renamingTabId = $state<string | null>(null);
  let renameDraft = $state('');
  let renameInputEl = $state<HTMLInputElement | null>(null);
  let confirmResetOpen = $state(false);
  let resetDialogEl = $state<HTMLDivElement | null>(null);
  let resetCancelEl = $state<HTMLButtonElement | null>(null);
  let resetReturnFocus: HTMLElement | null = null;

  const menuTab = $derived(tabs.find((tab) => tab.id === menuOpenTabId));

  onMount(() => {
    // Capture catches scroll events from inner scroll containers (the app's
    // <main>), which do not bubble up to the window.
    const onScroll = () => {
      if (menuOpenTabId) positionMenu();
    };
    window.addEventListener('scroll', onScroll, true);
    window.addEventListener('resize', onScroll);
    return () => {
      window.removeEventListener('scroll', onScroll, true);
      window.removeEventListener('resize', onScroll);
    };
  });

  function tabLabel(tab: DashboardTabConfig): string {
    return dashboardTabLabel(tab, (key) => t(key as Parameters<typeof t>[0]));
  }

  function positionMenu() {
    if (!menuTriggerEl || typeof window === 'undefined') return;
    const rect = menuTriggerEl.getBoundingClientRect();
    const width = 192;
    const menuHeight = 168;
    const left = Math.min(Math.max(8, rect.left), Math.max(8, window.innerWidth - width - 8));
    const top = Math.min(Math.max(8, rect.bottom + 6), Math.max(8, window.innerHeight - menuHeight - 8));
    menuPos = { left, top };
  }

  function closeMenu(restoreFocus = false) {
    menuOpenTabId = null;
    if (restoreFocus) {
      const trigger = menuTriggerEl;
      menuTriggerEl = null;
      tick().then(() => trigger?.focus());
    } else {
      menuTriggerEl = null;
    }
  }

  function toggleMenu(tabId: string, trigger: HTMLElement) {
    if (menuOpenTabId === tabId) {
      closeMenu();
      return;
    }
    menuTriggerEl = trigger;
    menuOpenTabId = tabId;
    positionMenu();
    tick().then(() => {
      menuEl?.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
    });
  }

  function handleWindowClick(e: MouseEvent) {
    if (!menuOpenTabId) return;
    const target = e.target as Node;
    if (menuEl?.contains(target) || menuTriggerEl?.contains(target)) return;
    closeMenu();
  }

  function handleGlobalKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape') return;
    if (confirmResetOpen) {
      e.preventDefault();
      closeResetDialog();
      return;
    }
    if (menuOpenTabId) {
      e.preventDefault();
      closeMenu(true);
    }
  }

  function trapFocus(e: KeyboardEvent, container: HTMLElement | null) {
    if (e.key !== 'Tab' || !container) return;
    const focusable = Array.from(
      container.querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled]), [href], [tabindex]:not([tabindex="-1"])')
    );
    if (focusable.length === 0) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    const active = document.activeElement;
    if (e.shiftKey) {
      if (active === first || active === container || !container.contains(active)) {
        e.preventDefault();
        last.focus();
      }
    } else if (active === last || active === container || !container.contains(active)) {
      e.preventDefault();
      first.focus();
    }
  }

  function handleMenuKeydown(e: KeyboardEvent) {
    if (e.key === 'Tab') {
      trapFocus(e, menuEl);
      return;
    }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' || !menuEl) return;
    e.preventDefault();
    const items = Array.from(menuEl.querySelectorAll<HTMLElement>('[role="menuitem"]'));
    if (items.length === 0) return;
    const idx = items.indexOf(document.activeElement as HTMLElement);
    const next = e.key === 'ArrowDown' ? (idx + 1) % items.length : (idx - 1 + items.length) % items.length;
    items[next].focus();
  }

  function openResetConfirm() {
    resetReturnFocus = menuTriggerEl;
    menuOpenTabId = null;
    menuTriggerEl = null;
    confirmResetOpen = true;
    tick().then(() => resetCancelEl?.focus());
  }

  function closeResetDialog() {
    confirmResetOpen = false;
    const target = resetReturnFocus;
    resetReturnFocus = null;
    tick().then(() => target?.focus());
  }

  function confirmReset() {
    const target = resetReturnFocus;
    confirmResetOpen = false;
    resetReturnFocus = null;
    onResetAll();
    tick().then(() => {
      if (target && target.isConnected) target.focus();
      else document.querySelector<HTMLElement>('[data-testid="dashboard-tab-options"]')?.focus();
    });
  }

  function handleResetDialogKeydown(e: KeyboardEvent) {
    trapFocus(e, resetDialogEl);
  }

  function submitNewTab(e: Event) {
    e.preventDefault();
    const clean = newTabName.trim();
    if (!clean) return;
    onAddTab(clean);
    newTabName = '';
    creatingTab = false;
  }

  function startRename(tab: DashboardTabConfig) {
    menuOpenTabId = null;
    menuTriggerEl = null;
    renamingTabId = tab.id;
    renameDraft = tabLabel(tab);
    tick().then(() => {
      renameInputEl?.focus();
      renameInputEl?.select();
    });
  }

  function submitRename(e: Event) {
    e.preventDefault();
    if (renamingTabId) {
      const tab = tabs.find((item) => item.id === renamingTabId);
      const clean = renameDraft.trim();
      if (clean && clean !== (tab ? tabLabel(tab) : '')) {
        onRenameTab(renamingTabId, clean);
      }
    }
    renamingTabId = null;
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleGlobalKeydown} />

<div class="flex flex-col gap-3">
  <div class="flex flex-col gap-2.5 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
    <div class="flex min-w-0 flex-nowrap items-center gap-1 overflow-x-auto pb-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden sm:pb-0" role="tablist" aria-label={t('nav.dashboard')}>
      {#each tabs as tab (tab.id)}
        {@const active = tab.id === activeTabId}
        {#if renamingTabId === tab.id}
          <form onsubmit={submitRename} class="inline-flex shrink-0 items-center gap-1 rounded-md border border-border bg-card px-1.5 py-0.5">
            <input
              bind:this={renameInputEl}
              type="text"
              bind:value={renameDraft}
              aria-label={t('dashboard.studio.tabNamePrompt')}
              class="h-6 w-28 bg-transparent text-xs text-foreground focus:outline-none"
            />
            <button type="submit" class="text-[11px] font-medium text-primary px-1 cursor-pointer">✓</button>
            <button type="button" onclick={() => { renamingTabId = null; }} class="text-[11px] text-muted-foreground px-1 cursor-pointer">×</button>
          </form>
        {:else}
          <div class="inline-flex shrink-0 items-center rounded-full transition-all {active
            ? 'bg-card text-foreground border border-border/80 shadow-2xs'
            : 'text-muted-foreground border border-transparent hover:bg-muted/60 hover:text-foreground'}">
            <button
              type="button"
              role="tab"
              aria-selected={active}
              data-dashboard-tab={tab.id}
              onclick={() => {
                closeMenu();
                onSelectTab(tab.id);
              }}
              class="inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-xs font-medium cursor-pointer"
            >
              <svg class="size-3.5 shrink-0 opacity-75" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75">
                <rect x="3" y="3" width="7" height="7" rx="1" />
                <rect x="14" y="3" width="7" height="7" rx="1" />
                <rect x="3" y="14" width="7" height="7" rx="1" />
                <rect x="14" y="14" width="7" height="7" rx="1" />
              </svg>
              <span class="whitespace-nowrap">{tabLabel(tab)}</span>
            </button>
            {#if active}
              <button
                type="button"
                aria-label={t('dashboard.studio.tabOptions')}
                aria-haspopup="menu"
                aria-expanded={menuOpenTabId === tab.id}
                data-testid="dashboard-tab-options"
                onclick={(e) => {
                  e.stopPropagation();
                  toggleMenu(tab.id, e.currentTarget);
                }}
                class="mr-1 inline-flex size-5 items-center justify-center rounded text-muted-foreground hover:bg-background/60 hover:text-foreground cursor-pointer"
              >
                <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="m6 9 6 6 6-6" />
                </svg>
              </button>
            {/if}
          </div>
        {/if}
      {/each}

      <div class="mx-1.5 hidden h-4 w-px bg-border sm:block"></div>

      {#if creatingTab}
        <form onsubmit={submitNewTab} class="inline-flex shrink-0 items-center gap-1 rounded-md border border-border bg-card px-2 py-1">
          <input
            type="text"
            bind:value={newTabName}
            placeholder={t('dashboard.studio.newDashboardPlaceholder')}
            class="h-6 w-32 bg-transparent text-xs text-foreground placeholder:text-muted-foreground focus:outline-none"
          />
          <button type="submit" class="rounded bg-primary px-2 py-0.5 text-[11px] font-medium text-primary-foreground cursor-pointer">
            {t('dashboard.studio.create')}
          </button>
          <button
            type="button"
            onclick={() => { creatingTab = false; newTabName = ''; }}
            class="px-1 text-xs text-muted-foreground hover:text-foreground cursor-pointer"
          >
            ×
          </button>
        </form>
      {:else}
        <button
          type="button"
          data-testid="add-dashboard-tab"
          onclick={() => { creatingTab = true; }}
          class="inline-flex h-8 shrink-0 items-center gap-1 whitespace-nowrap rounded-full px-3 text-xs font-medium text-muted-foreground hover:bg-muted/60 hover:text-foreground transition-colors cursor-pointer"
        >
          <span>+</span>
          <span>{t('dashboard.studio.addDashboard')}</span>
        </button>
      {/if}
    </div>

    <div class="flex w-full shrink-0 items-center justify-between gap-2 sm:w-auto sm:justify-end">
      <button
        type="button"
        data-testid="edit-cards-toggle"
        aria-pressed={editMode}
        onclick={onToggleEdit}
        class="inline-flex h-8 items-center gap-1.5 rounded-full border border-border/80 bg-card px-3.5 text-xs font-medium text-foreground shadow-2xs transition-all hover:bg-accent cursor-pointer"
      >
        {#if editMode}
          <svg class="size-3.5 text-emerald-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <polyline points="20 6 9 17 4 12" />
          </svg>
          <span>{t('dashboard.studio.done')}</span>
        {:else}
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75">
            <path d="M12 20h9" />
            <path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z" />
          </svg>
          <span>{t('dashboard.studio.editCards')}</span>
        {/if}
      </button>

      <button
        type="button"
        data-testid="open-add-card"
        onclick={onOpenAddCard}
        class="inline-flex h-8 items-center gap-1.5 rounded-full bg-foreground px-3.5 text-xs font-medium text-background shadow-xs transition-opacity hover:opacity-90 cursor-pointer"
      >
        <span>+</span>
        <span>{t('dashboard.studio.addCard')}</span>
      </button>
    </div>
  </div>

  {#if editMode}
    <p class="text-xs text-muted-foreground">{t('dashboard.studio.editHint')}</p>
  {/if}
</div>

{#if menuTab}
  <div
    use:portal
    bind:this={menuEl}
    role="menu"
    aria-label={t('dashboard.studio.tabOptions')}
    tabindex="-1"
    onkeydown={handleMenuKeydown}
    class="fixed z-50 w-48 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
    style:left={`${menuPos.left}px`}
    style:top={`${menuPos.top}px`}
  >
    <button
      type="button"
      role="menuitem"
      onclick={() => startRename(menuTab)}
      class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs hover:bg-accent focus:bg-accent focus:outline-none cursor-pointer"
    >
      {t('dashboard.studio.renameTab')}
    </button>
    <button
      type="button"
      role="menuitem"
      onclick={() => { closeMenu(); onDuplicateTab(menuTab.id); }}
      class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs hover:bg-accent focus:bg-accent focus:outline-none cursor-pointer"
    >
      {t('dashboard.studio.duplicateTab')}
    </button>
    <button
      type="button"
      role="menuitem"
      onclick={openResetConfirm}
      class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs hover:bg-accent focus:bg-accent focus:outline-none cursor-pointer"
    >
      {t('dashboard.studio.resetAll')}
    </button>
    {#if tabs.length > 1}
      <div class="my-1 h-px bg-border"></div>
      <button
        type="button"
        role="menuitem"
        onclick={async () => {
          const target = menuTab;
          closeMenu();
          if (!target) return;
          const label = dashboardTabLabel(target, (key) => t(key as Parameters<typeof t>[0]));
          const ok = await confirmAction({
            title: t('dashboard.studio.confirmDeleteTabTitle'),
            description: t('dashboard.studio.confirmDeleteTabDesc', { name: label }),
            confirmLabel: t('common.delete'),
            cancelLabel: t('common.cancel'),
            variant: 'destructive',
          });
          if (ok) onDeleteTab(target.id);
        }}
        class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs text-destructive hover:bg-destructive/10 focus:bg-destructive/10 focus:outline-none cursor-pointer"
      >
        {t('dashboard.studio.deleteTab')}
      </button>
    {/if}
  </div>
{/if}

{#if confirmResetOpen}
  <div use:portal class="fixed inset-0 z-[55] flex items-center justify-center bg-black/40 p-4 backdrop-blur-[1px]">
    <div
      bind:this={resetDialogEl}
      role="dialog"
      aria-modal="true"
      aria-labelledby="dashboard-reset-title"
      aria-describedby="dashboard-reset-desc"
      tabindex="-1"
      onkeydown={handleResetDialogKeydown}
      class="w-full max-w-sm rounded-lg border border-border bg-background p-5 text-foreground shadow-xl"
    >
      <h2 id="dashboard-reset-title" class="text-sm font-semibold">{t('dashboard.studio.resetAll')}</h2>
      <p id="dashboard-reset-desc" class="mt-2 text-xs text-muted-foreground">{t('dashboard.studio.resetConfirm')}</p>
      <div class="mt-4 flex justify-end gap-2">
        <button
          bind:this={resetCancelEl}
          type="button"
          onclick={closeResetDialog}
          class="rounded-md border border-input bg-background px-3 py-1.5 text-xs font-medium hover:bg-accent cursor-pointer"
        >
          {t('common.cancel')}
        </button>
        <button
          type="button"
          onclick={confirmReset}
          class="rounded-md bg-destructive px-3 py-1.5 text-xs font-medium text-destructive-foreground hover:opacity-90 cursor-pointer"
        >
          {t('dashboard.studio.resetAll')}
        </button>
      </div>
    </div>
  </div>
{/if}
