<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  export interface ColumnBarItem {
    label: string;
    value: number;
    formattedValue?: string;
    highlight?: boolean;
  }

  interface Props {
    title: string;
    items: ColumnBarItem[];
    actionLabel?: string;
    actionHref?: string;
    formatTick?: (v: number) => string;
    emptyLabel?: string;
  }

  let {
    title,
    items,
    actionLabel,
    actionHref,
    formatTick = (v) => String(Math.round(v)),
    emptyLabel,
  }: Props = $props();

  let activeIdx = $state<number | null>(null);
  let viewMode = $state<'chart' | 'table'>('chart');

  const W = 440;
  const H = 190;
  const padL = 44;
  const padR = 12;
  const padT = 12;
  const padB = 22;
  const innerW = W - padL - padR;
  const innerH = H - padT - padB;

  const maxY = $derived.by(() => {
    const peak = Math.max(1, ...items.map((d) => d.value));
    return Math.ceil(peak * 1.15);
  });

  const yTicks = $derived([0, maxY * 0.5, maxY]);
  const labelStride = $derived(Math.max(1, Math.ceil(items.length / 7)));
  const active = $derived(activeIdx !== null ? items[activeIdx] : null);

  function handleKeydown(e: KeyboardEvent) {
    if (items.length === 0) return;
    const last = items.length - 1;
    if (e.key === 'ArrowRight') {
      e.preventDefault();
      activeIdx = activeIdx === null ? 0 : Math.min(last, activeIdx + 1);
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault();
      activeIdx = activeIdx === null ? last : Math.max(0, activeIdx - 1);
    } else if (e.key === 'Home') {
      e.preventDefault();
      activeIdx = 0;
    } else if (e.key === 'End') {
      e.preventDefault();
      activeIdx = last;
    } else if (e.key === 'Escape') {
      activeIdx = null;
    }
  }
</script>

<div class="flex h-full flex-col rounded-lg border border-border bg-card">
  <div class="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border px-4">
    <h3 class="truncate text-xs font-medium text-foreground">{title}</h3>
    <div class="flex items-center gap-2 shrink-0">
      {#if active && viewMode === 'chart'}
        <span
          aria-live="polite"
          class="hidden sm:inline rounded border border-border bg-popover px-2 py-0.5 text-[11px] font-medium text-popover-foreground tabular-nums"
        >
          {active.label}: {active.formattedValue ?? formatTick(active.value)}
        </span>
      {/if}
      {#if items.length > 0}
        <div class="inline-flex items-center rounded-md border border-border bg-muted/40 p-0.5 text-[11px]">
          <button
            type="button"
            aria-pressed={viewMode === 'chart'}
            onclick={() => { viewMode = 'chart'; }}
            class="rounded-[4px] px-1.5 py-0.5 font-medium transition-colors cursor-pointer {viewMode === 'chart'
              ? 'bg-background text-foreground shadow-2xs'
              : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('dashboard.chart.viewChart')}
          </button>
          <button
            type="button"
            aria-pressed={viewMode === 'table'}
            onclick={() => { viewMode = 'table'; }}
            class="rounded-[4px] px-1.5 py-0.5 font-medium transition-colors cursor-pointer {viewMode === 'table'
              ? 'bg-background text-foreground shadow-2xs'
              : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('dashboard.chart.viewTable')}
          </button>
        </div>
      {/if}
      {#if actionLabel && actionHref}
        <button
          type="button"
          onclick={() => router.navigate(actionHref!)}
          class="hidden sm:inline text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
        >
          {actionLabel} →
        </button>
      {/if}
    </div>
  </div>

  <div class="flex flex-1 items-center p-4">
    {#if items.length === 0}
      <div class="flex flex-1 items-center justify-center py-8 text-xs text-muted-foreground">{emptyLabel ?? t('dashboard.studio.noItems')}</div>
    {:else if viewMode === 'table'}
      <div class="max-h-52 w-full overflow-auto rounded-md border border-border">
        <table class="w-full text-xs">
          <thead class="sticky top-0 bg-muted/80 text-muted-foreground backdrop-blur-xs">
            <tr>
              <th class="px-2.5 py-1.5 text-left font-medium">{t('dashboard.chart.colDate')}</th>
              <th class="px-2.5 py-1.5 text-right font-medium">{t('dashboard.chart.colValue')}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border/70">
            {#each items as item, idx (`bar-tbl-${item.label}-${idx}`)}
              <tr class="hover:bg-muted/30">
                <td class="px-2.5 py-1.5 text-foreground">{item.label}</td>
                <td class="px-2.5 py-1.5 text-right font-mono tabular-nums text-foreground">{item.formattedValue ?? formatTick(item.value)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      {@const step = innerW / items.length}
      {@const barW = Math.max(6, Math.min(26, step * 0.62))}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div
        role="application"
        tabindex="0"
        aria-label="{title} — {t('dashboard.chart.kbdHint')}"
        onkeydown={handleKeydown}
        onblur={() => { activeIdx = null; }}
        class="w-full rounded-md focus:outline-none focus:ring-1 focus:ring-ring"
      >
        <svg viewBox="0 0 {W} {H}" class="h-48 w-full overflow-visible" role="img" aria-label={title}>
          {#each yTicks as tv, i (i)}
            {@const ty = Math.round(padT + innerH - (tv / maxY) * innerH)}
            <line
              x1={padL}
              y1={ty}
              x2={W - padR}
              y2={ty}
              stroke="currentColor"
              class={i === 0 ? 'text-border' : 'text-border/60'}
              stroke-width="1"
            />
            <text x={padL - 8} y={ty + 3} text-anchor="end" class="fill-muted-foreground text-[10px] tabular-nums">
              {formatTick(tv)}
            </text>
          {/each}

          {#each items as item, idx (item.label + '-' + idx)}
            {@const barH = item.value > 0 ? Math.max(3, Math.round((item.value / maxY) * innerH)) : 2}
            {@const x = Math.round(padL + idx * step + (step - barW) / 2)}
            {@const y = Math.round(padT + innerH - barH)}
            <g
              role="group"
              aria-label={item.label}
              onmouseenter={() => { activeIdx = idx; }}
              onmouseleave={() => { activeIdx = null; }}
            >
              <title>{item.label}: {item.formattedValue ?? formatTick(item.value)}</title>
              <path
                d="M {x} {y + barH} L {x} {y + 3} Q {x} {y} {x + 3} {y} L {x + barW - 3} {y} Q {x + barW} {y} {x + barW} {y + 3} L {x + barW} {y + barH} Z"
                fill={item.highlight || activeIdx === idx ? '#3b82f6' : 'rgba(59, 130, 246, 0.78)'}
                opacity={activeIdx === null || activeIdx === idx ? 1 : 0.45}
                class="transition-all cursor-pointer"
              />
              {#if idx % labelStride === 0 || idx === items.length - 1}
                <text x={x + barW / 2} y={H - 4} text-anchor="middle" class="fill-muted-foreground text-[10px] tabular-nums">
                  {item.label}
                </text>
              {/if}
            </g>
          {/each}
        </svg>
      </div>
    {/if}
  </div>
</div>
