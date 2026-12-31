<script lang="ts">
  import { untrack } from 'svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import type { ApiResponse } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';
  import type { SavedView, SavedViewConfig } from './filterRules';
  import FavoritePinButton from './FavoritePinButton.svelte';

  interface Props {
    endpoint: string;
    collectionId?: string;
    activeViewId: string | null;
    currentConfig: SavedViewConfig;
    canShare?: boolean;
    onSelect: (view: SavedView | null) => void;
  }

  let { endpoint, collectionId = '', activeViewId, currentConfig, canShare = false, onSelect }: Props = $props();

  let views = $state<SavedView[]>([]);
  let lastEndpoint = '';
  let saveOpen = $state(false);
  let editOpen = $state(false);
  let draftName = $state('');
  let draftShared = $state(false);
  let saving = $state(false);
  let errorMsg = $state('');
  let containerEl = $state<HTMLDivElement | null>(null);
  let saveTriggerEl = $state<HTMLButtonElement | null>(null);
  let editTriggerEl = $state<HTMLButtonElement | null>(null);
  let popoverPos = $state<{ left: number; top: number } | null>(null);

  const activeView = $derived(views.find((v) => v.id === activeViewId) ?? null);

  async function loadViews(ep: string) {
    try {
      const res = await api.get<ApiResponse<SavedView[]>>(`${ep}/saved-views`);
      views = Array.isArray(res?.data) ? res.data : [];
    } catch {
      views = [];
    }
  }

  $effect(() => {
    if (endpoint && endpoint !== lastEndpoint) {
      lastEndpoint = endpoint;
      saveOpen = false;
      editOpen = false;
      errorMsg = '';
      untrack(() => { void loadViews(endpoint); });
    }
  });

  function handleWindowClick(e: MouseEvent) {
    if ((!saveOpen && !editOpen) || !containerEl) return;
    const target = e.target as HTMLElement | null;
    if (target?.closest?.('[data-saved-view-popover]')) return;
    if (!containerEl.contains(e.target as Node)) {
      saveOpen = false;
      editOpen = false;
    }
  }

  function closePopovers() {
    saveOpen = false;
    editOpen = false;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if ((saveOpen || editOpen) && e.key === 'Escape') closePopovers();
  }

  // Fixed popovers clamped to the viewport so they never slide off-screen on
  // a 390px phone even when the trigger sits near the right edge.
  function placePopover(trigger: HTMLElement | null) {
    if (!trigger || typeof window === 'undefined') {
      popoverPos = null;
      return;
    }
    const rect = trigger.getBoundingClientRect();
    const width = Math.min(272, window.innerWidth - 16);
    const left = Math.max(8, Math.min(rect.left, window.innerWidth - width - 8));
    popoverPos = { left, top: rect.bottom + 6 };
  }

  function openSavePopover() {
    editOpen = false;
    errorMsg = '';
    draftName = '';
    draftShared = false;
    saveOpen = !saveOpen;
    if (saveOpen) placePopover(saveTriggerEl);
  }

  function openEditPopover() {
    if (!activeView?.is_owner) return;
    saveOpen = false;
    errorMsg = '';
    draftName = activeView.name;
    draftShared = activeView.shared;
    editOpen = !editOpen;
    if (editOpen) placePopover(editTriggerEl);
  }

  async function createView(e: Event) {
    e.preventDefault();
    const cleanName = draftName.trim();
    if (!cleanName || saving) return;
    saving = true;
    errorMsg = '';
    try {
      const cfg = JSON.parse(JSON.stringify(currentConfig)) as SavedViewConfig;
      const res = await api.post<ApiResponse<SavedView>>(`${endpoint}/saved-views`, {
        name: cleanName,
        shared: canShare && draftShared,
        config: cfg,
      });
      if (res?.data) {
        views = [...views, res.data];
        onSelect(res.data);
        saveOpen = false;
      }
    } catch (err) {
      errorMsg = err instanceof ApiClientError ? err.message : t('schema.savedViews.saveFailed');
    } finally {
      saving = false;
    }
  }

  async function updateView(e: Event) {
    e.preventDefault();
    if (!activeView?.is_owner || saving) return;
    const cleanName = draftName.trim();
    if (!cleanName) return;
    saving = true;
    errorMsg = '';
    try {
      const cfg = JSON.parse(JSON.stringify(currentConfig)) as SavedViewConfig;
      const res = await api.patch<ApiResponse<SavedView>>(`${endpoint}/saved-views/${activeView.id}`, {
        name: cleanName,
        // Losing write permission must not silently turn an existing shared
        // view into a personal one.
        shared: canShare ? draftShared : activeView.shared,
        config: cfg,
      });
      if (res?.data) {
        views = views.map((v) => (v.id === res.data.id ? res.data : v));
        onSelect(res.data);
        editOpen = false;
      }
    } catch (err) {
      errorMsg = err instanceof ApiClientError ? err.message : t('schema.savedViews.saveFailed');
    } finally {
      saving = false;
    }
  }

  async function deleteView() {
    if (!activeView?.is_owner || saving) return;
    const ok = await confirmAction({
      title: t('schema.savedViews.confirmDeleteTitle'),
      description: t('schema.savedViews.confirmDeleteDesc', { name: activeView.name }),
      confirmLabel: t('common.delete'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    saving = true;
    errorMsg = '';
    try {
      await api.delete(`${endpoint}/saved-views/${activeView.id}`);
      const deletedId = activeView.id;
      views = views.filter((v) => v.id !== deletedId);
      editOpen = false;
      onSelect(null);
    } catch (err) {
      errorMsg = err instanceof ApiClientError ? err.message : t('schema.savedViews.deleteFailed');
    } finally {
      saving = false;
    }
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} onresize={closePopovers} onscroll={closePopovers} />

<div class="flex shrink-0 flex-nowrap items-center gap-1" bind:this={containerEl}>
  {#if views.length > 0}
    <div class="flex shrink-0 items-center gap-1 py-0.5">
      <button
        type="button"
        onclick={() => onSelect(null)}
        class="inline-flex shrink-0 whitespace-nowrap items-center h-7 px-2.5 rounded-md border text-xs transition-colors cursor-pointer {activeViewId === null
          ? 'bg-muted text-foreground border-border/80 font-medium'
          : 'bg-transparent text-muted-foreground border-transparent hover:bg-muted/60 hover:text-foreground'}"
      >{t('schema.savedViews.default')}</button>

      {#each views as view (view.id)}
        {@const active = activeViewId === view.id}
        <button
          type="button"
          data-saved-view={view.id}
          aria-pressed={active}
          onclick={() => onSelect(view)}
          class="inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 h-7 px-2.5 rounded-md border text-xs transition-colors cursor-pointer {active
            ? 'bg-muted text-foreground border-border/80 font-medium'
            : 'bg-transparent text-muted-foreground border-transparent hover:bg-muted/60 hover:text-foreground'}"
        >
          <span class="truncate max-w-[10rem]">{view.name}</span>
          {#if view.shared}
            <span
              class="text-[11px] text-muted-foreground tabular-nums"
              title={t('schema.savedViews.sharedBadge')}
            >· {t('schema.savedViews.sharedBadge')}</span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}

  {#if activeView && collectionId}
    <FavoritePinButton
      kind="saved_view"
      {collectionId}
      targetId={activeView.id}
      label={activeView.name}
      path={`/content/${collectionId}?view=${encodeURIComponent(activeView.id)}`}
      compact
    />
  {/if}
  {#if activeView?.is_owner}
    <div class="relative inline-flex items-center shrink-0">
      <button
        type="button"
        bind:this={editTriggerEl}
        data-testid="edit-saved-view-trigger"
        onclick={openEditPopover}
        class="inline-flex items-center gap-1 h-7 px-2 rounded-md border border-transparent hover:border-border bg-transparent hover:bg-muted/60 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
        aria-label={t('schema.savedViews.manage')}
        title={t('schema.savedViews.manage')}
      >
        <svg class="size-3.5 sm:size-3 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M12 20h9"></path>
          <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"></path>
        </svg>
        <span class="hidden sm:inline">{t('schema.savedViews.manage')}</span>
      </button>

      {#if editOpen}
        <div
          use:portal
          data-saved-view-popover
          role="dialog"
          aria-label={t('schema.savedViews.manage')}
          style={popoverPos ? `left:${popoverPos.left}px;top:${popoverPos.top}px` : ''}
          class="fixed z-50 w-[min(17rem,calc(100vw-2rem))] rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-3"
        >
        <form onsubmit={updateView} class="space-y-2.5">
          <div class="space-y-1">
            <label for="hg-edit-view-name" class="block text-[11px] font-medium text-muted-foreground">
              {t('schema.savedViews.nameLabel')}
            </label>
            <input
              id="hg-edit-view-name"
              type="text"
              maxlength="80"
              bind:value={draftName}
              class="h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </div>
          {#if canShare}
            <label class="flex items-center gap-2 text-xs text-foreground cursor-pointer">
              <input type="checkbox" bind:checked={draftShared} />
              <span>{t('schema.savedViews.shareWithTeam')}</span>
            </label>
          {/if}
          {#if errorMsg}
            <p class="text-[11px] text-destructive" role="alert">{errorMsg}</p>
          {/if}
          <div class="flex items-center justify-between gap-2 pt-1">
            <button
              type="button"
              data-testid="delete-saved-view"
              disabled={saving}
              onclick={deleteView}
              class="h-7 px-2 rounded-md text-xs font-medium text-destructive hover:bg-destructive/10 cursor-pointer disabled:opacity-50"
            >{t('common.delete')}</button>
            <div class="flex items-center gap-1.5">
              <button
                type="button"
                onclick={() => { editOpen = false; }}
                class="h-7 px-2 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
              >{t('common.cancel')}</button>
              <button
                type="submit"
                data-testid="update-saved-view"
                disabled={saving || draftName.trim() === ''}
                class="h-7 px-2.5 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium cursor-pointer disabled:opacity-50"
              >{t('schema.savedViews.update')}</button>
            </div>
          </div>
        </form>
        </div>
      {/if}
    </div>
  {/if}

  <div class="relative inline-flex items-center shrink-0">
    <button
      type="button"
      bind:this={saveTriggerEl}
      data-testid="save-view-trigger"
      onclick={openSavePopover}
      aria-label={t('schema.savedViews.save')}
      title={t('schema.savedViews.save')}
      class="inline-flex items-center gap-1 h-7 px-2 rounded-md border border-transparent hover:border-border bg-transparent hover:bg-muted/60 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
    >
      <svg class="size-3.5 sm:size-3 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"></path>
        <polyline points="17 21 17 13 7 13 7 21"></polyline>
        <polyline points="7 3 7 8 15 8"></polyline>
      </svg>
      <span class="hidden sm:inline">{t('schema.savedViews.save')}</span>
    </button>

    {#if saveOpen}
      <div
        use:portal
        data-saved-view-popover
        role="dialog"
        aria-label={t('schema.savedViews.save')}
        style={popoverPos ? `left:${popoverPos.left}px;top:${popoverPos.top}px` : ''}
        class="fixed z-50 w-[min(17rem,calc(100vw-2rem))] rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-3"
      >
      <form onsubmit={createView} class="space-y-2.5">
        <div class="space-y-1">
          <label for="hg-new-view-name" class="block text-[11px] font-medium text-muted-foreground">
            {t('schema.savedViews.nameLabel')}
          </label>
          <input
            id="hg-new-view-name"
            type="text"
            maxlength="80"
            bind:value={draftName}
            placeholder={t('schema.savedViews.namePlaceholder')}
            class="h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>
        {#if canShare}
          <label class="flex items-center gap-2 text-xs text-foreground cursor-pointer">
            <input type="checkbox" bind:checked={draftShared} />
            <span>{t('schema.savedViews.shareWithTeam')}</span>
          </label>
        {/if}
        {#if errorMsg}
          <p class="text-[11px] text-destructive" role="alert">{errorMsg}</p>
        {/if}
        <div class="flex items-center justify-end gap-1.5 pt-1">
          <button
            type="button"
            onclick={() => { saveOpen = false; }}
            class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
          >{t('common.cancel')}</button>
          <button
            type="submit"
            data-testid="confirm-save-view"
            disabled={saving || draftName.trim() === ''}
            class="h-7 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium cursor-pointer disabled:opacity-50"
          >{t('schema.savedViews.saveConfirm')}</button>
        </div>
      </form>
      </div>
    {/if}
  </div>
</div>
