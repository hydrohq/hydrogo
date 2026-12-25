<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  export interface ScrollListRow {
    id: string;
    title: string;
    subtitle: string;
    rightLabel?: string;
    badge?: string;
    badgeTone?: 'amber' | 'green' | 'red' | 'blue' | 'muted';
    dotColor?: string;
    href?: string;
  }

  interface Props {
    title: string;
    rows: ScrollListRow[];
    actionLabel?: string;
    actionHref?: string;
    emptyLabel?: string;
  }

  let {
    title,
    rows,
    actionLabel,
    actionHref,
    emptyLabel,
  }: Props = $props();

  function badgeClasses(tone: ScrollListRow['badgeTone']): string {
    switch (tone) {
      case 'amber':
        return 'bg-amber-500/15 text-amber-600 dark:text-amber-400 border-amber-500/25';
      case 'green':
        return 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400 border-emerald-500/25';
      case 'red':
        return 'bg-red-500/15 text-red-600 dark:text-red-400 border-red-500/25';
      case 'blue':
        return 'bg-blue-500/15 text-blue-600 dark:text-blue-400 border-blue-500/25';
      default:
        return 'bg-muted text-muted-foreground border-border';
    }
  }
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

  <div class="flex-1 overflow-y-auto divide-y divide-border/60 max-h-[380px]">
    {#if rows.length === 0}
      <div class="flex h-40 items-center justify-center px-4 text-xs text-muted-foreground">{emptyLabel ?? t('dashboard.studio.noItems')}</div>
    {:else}
      {#each rows as row (row.id)}
        <button
          type="button"
          onclick={() => row.href && router.navigate(row.href)}
          class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left transition-colors {row.href ? 'hover:bg-muted/35 cursor-pointer' : 'cursor-default'}"
        >
          <div class="flex min-w-0 items-start gap-2.5">
            <span
              class="mt-1.5 size-2 shrink-0 rounded-full"
              style="background-color: {row.dotColor || '#3b82f6'};"
            ></span>
            <div class="min-w-0">
              <div class="truncate text-xs font-medium text-foreground">{row.title}</div>
              <div class="mt-0.5 truncate text-[11px] text-muted-foreground">{row.subtitle}</div>
            </div>
          </div>

          <div class="flex shrink-0 items-center gap-2">
            {#if row.badge}
              <span class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-medium {badgeClasses(row.badgeTone)}">
                {row.badge}
              </span>
            {/if}
            {#if row.rightLabel}
              <span class="text-[11px] text-muted-foreground tabular-nums">{row.rightLabel}</span>
            {/if}
          </div>
        </button>
      {/each}
    {/if}
  </div>
</div>
