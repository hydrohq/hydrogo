<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  export interface FunnelStageItem {
    label: string;
    count: number;
    pctOfPrev?: number;
  }

  interface Props {
    title: string;
    stages: FunnelStageItem[];
    actionLabel?: string;
    actionHref?: string;
    emptyLabel?: string;
  }

  let {
    title,
    stages,
    actionLabel,
    actionHref,
    emptyLabel,
  }: Props = $props();

  const maxCount = $derived(Math.max(1, ...stages.map((s) => s.count)));
</script>

<div class="hydro-card flex h-full flex-col rounded-2xl border border-border/80 bg-card">
  <div class="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border/70 px-4">
    <h3 class="truncate text-xs font-semibold text-foreground">{title}</h3>
    {#if actionLabel && actionHref}
      <button
        type="button"
        onclick={() => router.navigate(actionHref!)}
        class="shrink-0 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
      >
        {actionLabel} →
      </button>
    {/if}
  </div>

  <div class="flex flex-1 flex-col justify-center gap-3 p-3 sm:p-4">
    {#if stages.length === 0}
      <div class="py-8 text-center text-xs text-muted-foreground">{emptyLabel ?? t('dashboard.studio.noItems')}</div>
    {:else}
      {#each stages as st, i (st.label)}
        {@const pctWidth = st.count > 0 ? Math.max(6, Math.round((st.count / maxCount) * 100)) : 2}
        <div class="grid grid-cols-[72px_1fr_auto] sm:grid-cols-[88px_1fr_auto] items-center gap-2 sm:gap-3 text-xs">
          <span class="truncate text-muted-foreground">{st.label}</span>
          <div class="flex items-center gap-2 min-w-0">
            <div
              class="h-5 rounded-full bg-gradient-to-r from-blue-600 to-sky-400 transition-all duration-300"
              style="width: {pctWidth}%"
            ></div>
            <span class="font-medium text-foreground tabular-nums">{st.count}</span>
          </div>
          <span class="w-20 sm:w-24 text-right text-[11px] text-muted-foreground tabular-nums">
            {#if i > 0 && st.pctOfPrev !== undefined}
              {t('dashboard.studio.carriedOn', { pct: st.pctOfPrev })}
            {/if}
          </span>
        </div>
      {/each}
    {/if}
  </div>
</div>
