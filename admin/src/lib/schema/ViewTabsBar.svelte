<script lang="ts">
  import { untrack } from 'svelte';
  import { api } from '$lib/api/client';
  import type { ApiResponse, ViewTab } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';

  interface Props {
    endpoint: string;
    tabs: ViewTab[];
    activeTabId: string | null;
    refreshKey?: number;
    onSelect: (tab: ViewTab | null) => void;
  }

  let { endpoint, tabs, activeTabId, refreshKey = 0, onSelect }: Props = $props();

  let counts = $state<Record<string, number>>({});
  let lastFetchKey = '';

  async function loadCounts(ep: string) {
    try {
      const res = await api.get<ApiResponse<{ tabs?: { id: string; count: number }[] }>>(
        `${ep}/views/counts`
      );
      const map: Record<string, number> = {};
      for (const entry of res?.data?.tabs ?? []) {
        map[entry.id] = entry.count;
      }
      counts = map;
    } catch {
      // Counts are advisory badges; ignore errors so tabs stay usable.
    }
  }

  $effect(() => {
    const key = `${endpoint}|${refreshKey}`;
    if (endpoint && key !== lastFetchKey) {
      lastFetchKey = key;
      untrack(() => { void loadCounts(endpoint); });
    }
  });
</script>

{#if tabs.length > 0}
  <div class="flex shrink-0 flex-nowrap items-center gap-1" role="tablist" aria-label={t('schema.views.all')}>
    <button
      type="button"
      role="tab"
      aria-selected={activeTabId === null}
      onclick={() => onSelect(null)}
      class="inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 h-7 px-2.5 rounded-md border text-xs transition-colors cursor-pointer {activeTabId === null
        ? 'bg-muted text-foreground border-border/80 font-medium'
        : 'bg-transparent text-muted-foreground border-transparent hover:bg-muted/60 hover:text-foreground'}"
    >
      <span>{t('schema.views.all')}</span>
    </button>
    {#each tabs as tab (tab.id)}
      {@const active = activeTabId === tab.id}
      <button
        type="button"
        role="tab"
        aria-selected={active}
        data-view-tab={tab.id}
        onclick={() => onSelect(tab)}
        class="inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 h-7 px-2.5 rounded-md border text-xs transition-colors cursor-pointer {active
          ? 'bg-muted text-foreground border-border/80 font-medium'
          : 'bg-transparent text-muted-foreground border-transparent hover:bg-muted/60 hover:text-foreground'}"
      >
        <span>{tab.label}</span>
        {#if counts[tab.id] !== undefined}
          <span
            class="text-[11px] font-mono tabular-nums text-muted-foreground"
            data-tab-count={tab.id}
          >
            {counts[tab.id]}
          </span>
        {/if}
      </button>
    {/each}
  </div>
{/if}
