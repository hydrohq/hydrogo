<script lang="ts">
  import { tick } from 'svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';
  import {
    DASHBOARD_CARD_CATALOG,
    type CardCategory,
    type DashboardCardDefinition,
  } from './cardCatalog';
  import type { CardHeight, CardWidth } from '$lib/stores/dashboardLayout.svelte';

  interface Props {
    open: boolean;
    tabName: string;
    activeCardIds: Set<string>;
    availableIds: Set<string>;
    onClose: () => void;
    onAdd: (cardId: string, w: CardWidth, h: CardHeight) => void;
  }

  let { open, tabName, activeCardIds, availableIds, onClose, onAdd }: Props = $props();

  let query = $state('');
  let category = $state<'all' | CardCategory>('all');
  let drawerPanelEl = $state<HTMLElement | null>(null);
  let searchInputEl = $state<HTMLInputElement | null>(null);
  let returnFocusEl: HTMLElement | null = null;

  $effect(() => {
    if (open) {
      returnFocusEl = typeof document !== 'undefined' ? (document.activeElement as HTMLElement | null) : null;
      tick().then(() => searchInputEl?.focus());
    } else if (returnFocusEl) {
      const target = returnFocusEl;
      returnFocusEl = null;
      tick().then(() => target.focus());
    }
  });

  function handleKeydown(e: KeyboardEvent) {
    if (!open) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
      return;
    }
    if (e.key !== 'Tab' || !drawerPanelEl) return;
    const focusable = Array.from(
      drawerPanelEl.querySelectorAll<HTMLElement>(
        'button:not([disabled]), input:not([disabled]), [href], [tabindex]:not([tabindex="-1"])'
      )
    );
    if (focusable.length === 0) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    const active = document.activeElement;
    if (e.shiftKey) {
      if (active === first || !drawerPanelEl.contains(active)) {
        e.preventDefault();
        last.focus();
      }
    } else if (active === last || !drawerPanelEl.contains(active)) {
      e.preventDefault();
      first.focus();
    }
  }

  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return DASHBOARD_CARD_CATALOG.filter((item) => {
      if (!availableIds.has(item.id)) return false;
      if (category !== 'all' && item.category !== category) return false;
      if (!q) return true;
      const title = t(item.titleKey as Parameters<typeof t>[0]).toLowerCase();
      const desc = t(item.descriptionKey as Parameters<typeof t>[0]).toLowerCase();
      return title.includes(q) || desc.includes(q);
    });
  });

  const sections: Array<{ cat: CardCategory; labelKey: string }> = [
    { cat: 'metrics', labelKey: 'dashboard.studio.catMetrics' },
    { cat: 'charts', labelKey: 'dashboard.studio.catCharts' },
    { cat: 'lists', labelKey: 'dashboard.studio.catLists' },
  ];

  function groupedByCat(cat: CardCategory): DashboardCardDefinition[] {
    return filtered.filter((c) => c.category === cat);
  }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
  <div use:portal class="fixed inset-0 z-[55] flex justify-end bg-black/40 backdrop-blur-[1px]" role="dialog" aria-modal="true" aria-label={t('dashboard.studio.drawerTitle')}>
    <button type="button" class="flex-1 cursor-default" tabindex="-1" aria-label={t('dashboard.studio.cancel')} onclick={onClose}></button>
    <aside bind:this={drawerPanelEl} class="flex h-full w-full max-w-md flex-col border-l border-border bg-background text-foreground shadow-2xl">
      <div class="flex items-start justify-between border-b border-border px-5 py-4">
        <div>
          <h2 class="text-sm font-semibold">{t('dashboard.studio.drawerTitle')}</h2>
          <p class="mt-0.5 text-xs text-muted-foreground">{t('dashboard.studio.addingTo', { name: tabName })}</p>
        </div>
        <button
          type="button"
          onclick={onClose}
          aria-label={t('dashboard.studio.cancel')}
          class="inline-flex size-7 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
        >
          ×
        </button>
      </div>

      <div class="space-y-3 border-b border-border px-5 py-3">
        <input
          bind:this={searchInputEl}
          type="search"
          bind:value={query}
          placeholder={t('dashboard.studio.searchCards')}
          class="h-8 w-full rounded-md border border-input bg-muted/30 px-3 text-xs text-foreground placeholder:text-muted-foreground focus:border-ring focus:outline-none"
        />
        <div class="flex flex-wrap gap-1.5">
          {#each [
            { id: 'all', key: 'dashboard.studio.catAll' },
            { id: 'metrics', key: 'dashboard.studio.catMetrics' },
            { id: 'charts', key: 'dashboard.studio.catCharts' },
            { id: 'lists', key: 'dashboard.studio.catLists' },
          ] as pill (pill.id)}
            <button
              type="button"
              onclick={() => { category = pill.id as 'all' | CardCategory; }}
              class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer {category === pill.id
                ? 'bg-accent text-foreground'
                : 'text-muted-foreground hover:bg-muted/60 hover:text-foreground'}"
            >
              {t(pill.key as Parameters<typeof t>[0])}
            </button>
          {/each}
        </div>
      </div>

      <div class="flex-1 overflow-y-auto px-5 py-4 space-y-5">
        {#each sections as sec (sec.cat)}
          {@const items = groupedByCat(sec.cat)}
          {#if items.length > 0}
            <div class="space-y-2">
              <h3 class="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                {t(sec.labelKey as Parameters<typeof t>[0])}
              </h3>
              <div class="space-y-2">
                {#each items as item (item.id)}
                  {@const onPage = activeCardIds.has(item.id)}
                  <div class="flex items-center justify-between gap-3 rounded-lg border border-border bg-card p-3">
                    <div class="flex min-w-0 items-center gap-3">
                      <div class="flex h-10 w-14 shrink-0 items-center justify-center rounded border border-border/80 bg-muted/40">
                        {#if item.previewKind === 'spark'}
                          <svg viewBox="0 0 40 20" class="h-4 w-8 text-blue-500">
                            <polyline fill="none" stroke="currentColor" stroke-width="2" points="3,15 13,12 24,14 36,5" />
                          </svg>
                        {:else if item.previewKind === 'line'}
                          <svg viewBox="0 0 40 20" class="h-4 w-8">
                            <polyline fill="none" stroke="#3b82f6" stroke-width="1.8" points="3,16 14,9 25,11 36,4" />
                            <polyline fill="none" stroke="#f97316" stroke-width="1.8" points="3,17 14,13 25,8 36,6" />
                          </svg>
                        {:else if item.previewKind === 'donut'}
                          <svg viewBox="0 0 24 24" class="size-5">
                            <circle cx="12" cy="12" r="7" fill="none" stroke="#3b82f6" stroke-width="4" stroke-dasharray="28 16" />
                            <circle cx="12" cy="12" r="7" fill="none" stroke="#10b981" stroke-width="4" stroke-dasharray="14 30" stroke-dashoffset="-28" />
                          </svg>
                        {:else if item.previewKind === 'funnel'}
                          <div class="flex flex-col gap-1 w-8">
                            <div class="h-1 w-8 rounded-xs bg-blue-500"></div>
                            <div class="h-1 w-6 rounded-xs bg-blue-500/80"></div>
                            <div class="h-1 w-4 rounded-xs bg-blue-500/60"></div>
                          </div>
                        {:else if item.previewKind === 'segmented'}
                          <div class="flex h-2 w-9 gap-0.5">
                            <div class="h-full w-4 rounded-l-xs bg-blue-700"></div>
                            <div class="h-full w-3 bg-blue-500"></div>
                            <div class="h-full w-2 rounded-r-xs bg-blue-300"></div>
                          </div>
                        {:else if item.previewKind === 'bar'}
                          <div class="flex items-end gap-1 h-4">
                            <div class="w-1.5 h-2 bg-blue-500 rounded-t-xs"></div>
                            <div class="w-1.5 h-4 bg-blue-500 rounded-t-xs"></div>
                            <div class="w-1.5 h-3 bg-blue-500 rounded-t-xs"></div>
                            <div class="w-1.5 h-3.5 bg-blue-500 rounded-t-xs"></div>
                          </div>
                        {:else if item.previewKind === 'heatmap'}
                          <div class="grid grid-cols-4 gap-0.5">
                            <div class="size-1.5 rounded-[1px] bg-primary/20"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/60"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/35"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/50"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/20"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/80"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/40"></div>
                            <div class="size-1.5 rounded-[1px] bg-muted"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/45"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary/65"></div>
                            <div class="size-1.5 rounded-[1px] bg-primary"></div>
                          </div>
                        {:else}
                          <div class="flex flex-col gap-1 w-8">
                            <div class="h-1 w-full rounded bg-muted-foreground/50"></div>
                            <div class="h-1 w-3/4 rounded bg-muted-foreground/35"></div>
                            <div class="h-1 w-5/6 rounded bg-muted-foreground/25"></div>
                          </div>
                        {/if}
                      </div>

                      <div class="min-w-0">
                        <div class="flex items-center gap-2">
                          <span class="truncate text-xs font-medium">{t(item.titleKey as Parameters<typeof t>[0])}</span>
                          {#if onPage}
                            <span class="shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
                              {t('dashboard.studio.onPage')}
                            </span>
                          {/if}
                        </div>
                        <p class="mt-0.5 line-clamp-1 text-[11px] text-muted-foreground">
                          {t(item.descriptionKey as Parameters<typeof t>[0])}
                        </p>
                      </div>
                    </div>

                    <div class="flex shrink-0 items-center gap-2">
                      <span class="text-[11px] font-mono text-muted-foreground">{item.defaultW}×{item.defaultH}</span>
                      <button
                        type="button"
                        data-add-card-id={item.id}
                        onclick={() => onAdd(item.id, item.defaultW, item.defaultH)}
                        aria-label={`${t('dashboard.studio.addCard')}: ${t(item.titleKey as Parameters<typeof t>[0])}`}
                        class="inline-flex size-7 items-center justify-center rounded-md border border-input bg-background text-sm font-medium hover:bg-accent cursor-pointer"
                      >
                        +
                      </button>
                    </div>
                  </div>
                {/each}
              </div>
            </div>
          {/if}
        {/each}
      </div>
    </aside>
  </div>
{/if}
