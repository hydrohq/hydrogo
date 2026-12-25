<script lang="ts" module>
  let barGradSeq = 0;
</script>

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

  const stdGradId = `bar-std-${++barGradSeq}`;
  const hiGradId = `bar-hi-${barGradSeq}`;

  let activeIdx = $state<number | null>(null);
  let viewMode = $state<'chart' | 'table'>('chart');

  const W = 440;
  const H = 190;
  const padL = 44;
  const padR = 12;
  const padT = 16;
  const padB = 24;
  const innerW = W - padL - padR;
  const innerH = H - padT - padB;

  const maxY = $derived.by(() => {
    const peak = Math.max(1, ...items.map((d) => d.value));
    return Math.ceil(peak * 1.15);
  });

  const yTicks = $derived([0, maxY * 0.5, maxY]);
  const labelStride = $derived(Math.max(1, Math.ceil(items.length / 7)));
  const active = $derived(activeIdx !== null ? items[activeIdx] : null);

  function shouldShowXLabel(idx: number): boolean {
    const last = items.length - 1;
    if (idx === 0 || idx === last) return true;
    return idx % labelStride === 0 && last - idx >= Math.max(2, Math.ceil(labelStride * 0.75));
  }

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

<div class="hydro-card flex h-full flex-col rounded-2xl border border-border/80 bg-card">
  <div class="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border/70 px-4">
    <h3 class="truncate text-xs font-semibold text-foreground">{title}</h3>
    <div class="flex items-center gap-2 shrink-0">
      {#if active && viewMode === 'chart'}
        <span
          aria-live="polite"
          class="hidden sm:inline rounded-full bg-foreground px-2.5 py-0.5 text-[11px] font-medium text-background shadow-sm tabular-nums"
        >
          {active.label}: {active.formattedValue ?? formatTick(active.value)}
        </span>
      {/if}
      {#if items.length > 0}
        <div class="inline-flex items-center rounded-full border border-border/80 bg-muted/50 p-0.5 text-[11px]">
          <button
            type="button"
            aria-pressed={viewMode === 'chart'}
            onclick={() => { viewMode = 'chart'; }}
            class="rounded-full px-2.5 py-0.5 font-medium transition-all cursor-pointer {viewMode === 'chart'
              ? 'bg-card text-foreground shadow-2xs'
              : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('dashboard.chart.viewChart')}
          </button>
          <button
            type="button"
            aria-pressed={viewMode === 'table'}
            onclick={() => { viewMode = 'table'; }}
            class="rounded-full px-2.5 py-0.5 font-medium transition-all cursor-pointer {viewMode === 'table'
              ? 'bg-card text-foreground shadow-2xs'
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
      <div class="max-h-52 w-full overflow-auto rounded-xl border border-border/80">
        <table class="w-full text-xs">
          <thead class="sticky top-0 bg-muted/80 text-muted-foreground backdrop-blur-xs">
            <tr>
              <th class="px-3 py-2 text-left font-medium">{t('dashboard.chart.colDate')}</th>
              <th class="px-3 py-2 text-right font-medium">{t('dashboard.chart.colValue')}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border/60">
            {#each items as item, idx (`bar-tbl-${item.label}-${idx}`)}
              <tr class="hover:bg-muted/30">
                <td class="px-3 py-2 text-foreground">{item.label}</td>
                <td class="px-3 py-2 text-right font-mono tabular-nums text-foreground">{item.formattedValue ?? formatTick(item.value)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      {@const step = innerW / items.length}
      {@const barW = Math.max(8, Math.min(28, step * 0.6))}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div
        role="application"
        tabindex="0"
        aria-label="{title} — {t('dashboard.chart.kbdHint')}"
        onkeydown={handleKeydown}
        onblur={() => { activeIdx = null; }}
        class="w-full rounded-lg focus:outline-none focus-visible:ring-1 focus-visible:ring-primary/35"
      >
        <svg viewBox="0 0 {W} {H}" class="h-48 w-full overflow-visible" role="img" aria-label={title}>
          <defs>
            <linearGradient id={stdGradId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="#3b82f6" stop-opacity="0.95" />
              <stop offset="100%" stop-color="#6366f1" stop-opacity="0.55" />
            </linearGradient>
            <linearGradient id={hiGradId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="#f59e0b" stop-opacity="1" />
              <stop offset="100%" stop-color="#f97316" stop-opacity="0.72" />
            </linearGradient>
          </defs>

          {#each yTicks as tv, i (i)}
            {@const ty = Math.round(padT + innerH - (tv / maxY) * innerH)}
            <line
              x1={padL}
              y1={ty}
              x2={W - padR}
              y2={ty}
              stroke="currentColor"
              stroke-dasharray={i === 0 ? undefined : '3 3'}
              class={i === 0 ? 'text-border' : 'text-border/45'}
              stroke-width="1"
            />
            <text x={padL - 8} y={ty + 3} text-anchor="end" class="fill-muted-foreground text-[10px] tabular-nums">
              {formatTick(tv)}
            </text>
          {/each}

          {#each items as item, idx (item.label + '-' + idx)}
            {@const barH = item.value > 0 ? Math.max(8, Math.round((item.value / maxY) * innerH)) : 4}
            {@const x = Math.round(padL + idx * step + (step - barW) / 2)}
            {@const y = Math.round(padT + innerH - barH)}
            {@const isHot = item.highlight || activeIdx === idx}
            <g
              role="group"
              aria-label={item.label}
              onmouseenter={() => { activeIdx = idx; }}
              onmouseleave={() => { activeIdx = null; }}
            >
              <title>{item.label}: {item.formattedValue ?? formatTick(item.value)}</title>
              <!-- Capsule background track (Orbian / Wellora inspired) -->
              <rect {x} y={padT} width={barW} height={innerH} rx={Math.min(7, barW / 2)} fill="currentColor" class="text-muted/45" />
              <rect
                {x}
                {y}
                width={barW}
                height={barH}
                rx={Math.min(7, barW / 2)}
                fill={isHot ? `url(#${hiGradId})` : `url(#${stdGradId})`}
                opacity={activeIdx === null || activeIdx === idx ? 1 : 0.45}
                class="transition-all cursor-pointer"
              />
              {#if shouldShowXLabel(idx)}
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
