<script lang="ts">
  import type { DashboardTabConfig } from '$lib/stores/dashboardLayout.svelte';
  import { t } from '$lib/i18n/index.svelte';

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
  let menuContainerEl = $state<HTMLDivElement | null>(null);
  let creatingTab = $state(false);
  let newTabName = $state('');
  let renamingTabId = $state<string | null>(null);
  let renameDraft = $state('');

  function tabLabel(tab: DashboardTabConfig): string {
    if (tab.id === 'overview') return t('dashboard.studio.tabOverview');
    if (tab.id === 'revenue') return t('dashboard.studio.tabRevenue');
    if (tab.id === 'operations') return t('dashboard.studio.tabOperations');
    return tab.name;
  }

  function handleWindowClick(e: MouseEvent) {
    if (menuOpenTabId && menuContainerEl && !menuContainerEl.contains(e.target as Node)) {
      menuOpenTabId = null;
    }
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
    renamingTabId = tab.id;
    renameDraft = tabLabel(tab);
  }

  function submitRename(e: Event) {
    e.preventDefault();
    if (renamingTabId && renameDraft.trim()) {
      onRenameTab(renamingTabId, renameDraft.trim());
    }
    renamingTabId = null;
  }
</script>

<svelte:window onclick={handleWindowClick} />

<div class="flex flex-col gap-3">
  <div class="flex flex-col gap-2.5 border-b border-border pb-3 sm:flex-row sm:items-center sm:justify-between">
    <div class="flex min-w-0 items-center gap-1 overflow-x-auto pb-0.5 sm:pb-0" role="tablist" aria-label={t('nav.dashboard')} bind:this={menuContainerEl}>
      {#each tabs as tab (tab.id)}
        {@const active = tab.id === activeTabId}
        {#if renamingTabId === tab.id}
          <form onsubmit={submitRename} class="inline-flex items-center gap-1 rounded-md border border-border bg-card px-1.5 py-0.5">
            <input
              type="text"
              bind:value={renameDraft}
              aria-label={t('dashboard.studio.tabNamePrompt')}
              class="h-6 w-28 bg-transparent text-xs text-foreground focus:outline-none"
            />
            <button type="submit" class="text-[11px] font-medium text-primary px-1 cursor-pointer">✓</button>
            <button type="button" onclick={() => { renamingTabId = null; }} class="text-[11px] text-muted-foreground px-1 cursor-pointer">×</button>
          </form>
        {:else}
          <div class="relative inline-flex shrink-0 items-center">
            <button
              type="button"
              role="tab"
              aria-selected={active}
              data-dashboard-tab={tab.id}
              onclick={() => {
                menuOpenTabId = null;
                onSelectTab(tab.id);
              }}
              class="inline-flex h-8 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-colors cursor-pointer {active
                ? 'bg-accent text-foreground'
                : 'text-muted-foreground hover:bg-muted/60 hover:text-foreground'}"
            >
              <svg class="size-3.5 shrink-0 opacity-75" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75">
                <rect x="3" y="3" width="7" height="7" rx="1" />
                <rect x="14" y="3" width="7" height="7" rx="1" />
                <rect x="3" y="14" width="7" height="7" rx="1" />
                <rect x="14" y="14" width="7" height="7" rx="1" />
              </svg>
              <span>{tabLabel(tab)}</span>
              {#if active}
                <span
                  role="button"
                  tabindex="0"
                  aria-label={t('dashboard.studio.tabOptions')}
                  data-testid="dashboard-tab-options"
                  onclick={(e) => {
                    e.stopPropagation();
                    menuOpenTabId = menuOpenTabId === tab.id ? null : tab.id;
                  }}
                  onkeydown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      e.stopPropagation();
                      menuOpenTabId = menuOpenTabId === tab.id ? null : tab.id;
                    }
                  }}
                  class="ml-0.5 inline-flex size-4 items-center justify-center rounded hover:bg-background/60 text-muted-foreground"
                >
                  <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="m6 9 6 6 6-6" />
                  </svg>
                </span>
              {/if}
            </button>

            {#if menuOpenTabId === tab.id}
              <div
                role="menu"
                class="absolute left-0 top-full z-40 mt-1.5 w-48 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
              >
                <button
                  type="button"
                  role="menuitem"
                  onclick={() => startRename(tab)}
                  class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs hover:bg-accent cursor-pointer"
                >
                  {t('dashboard.studio.renameTab')}
                </button>
                <button
                  type="button"
                  role="menuitem"
                  onclick={() => { menuOpenTabId = null; onDuplicateTab(tab.id); }}
                  class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs hover:bg-accent cursor-pointer"
                >
                  {t('dashboard.studio.duplicateTab')}
                </button>
                <button
                  type="button"
                  role="menuitem"
                  onclick={() => { menuOpenTabId = null; onResetAll(); }}
                  class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs hover:bg-accent cursor-pointer"
                >
                  {t('dashboard.studio.resetAll')}
                </button>
                {#if tabs.length > 1}
                  <div class="my-1 h-px bg-border"></div>
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => { menuOpenTabId = null; onDeleteTab(tab.id); }}
                    class="flex w-full items-center rounded-md px-2.5 py-1.5 text-xs text-destructive hover:bg-destructive/10 cursor-pointer"
                  >
                    {t('dashboard.studio.deleteTab')}
                  </button>
                {/if}
              </div>
            {/if}
          </div>
        {/if}
      {/each}

      <div class="mx-1.5 hidden h-4 w-px bg-border sm:block"></div>

      {#if creatingTab}
        <form onsubmit={submitNewTab} class="inline-flex items-center gap-1 rounded-md border border-border bg-card px-2 py-1">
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
          class="inline-flex h-8 shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2.5 text-xs font-medium text-muted-foreground hover:bg-muted/60 hover:text-foreground transition-colors cursor-pointer"
        >
          <span>+</span>
          <span>{t('dashboard.studio.addDashboard')}</span>
        </button>
      {/if}
    </div>

    <div class="flex shrink-0 items-center justify-end gap-2">
      <button
        type="button"
        data-testid="edit-cards-toggle"
        aria-pressed={editMode}
        onclick={onToggleEdit}
        class="inline-flex h-8 items-center gap-1.5 rounded-md border border-input bg-background px-3 text-xs font-medium text-foreground transition-colors hover:bg-accent cursor-pointer"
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
        class="inline-flex h-8 items-center gap-1.5 rounded-md bg-foreground px-3 text-xs font-medium text-background transition-opacity hover:opacity-90 cursor-pointer"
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
