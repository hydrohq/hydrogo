<script lang="ts">
  import { exactToPlotMagnitude, formatExactDecimal, type FormatExactOptions } from '$lib/formatExactDecimal';
  import type { ChartSeriesRow } from './BarChart.svelte';

  interface Props {
    title: string;
    rows: ChartSeriesRow[];
    format?: FormatExactOptions;
    emptyLabel?: string;
    emptyValueLabel?: string;
  }

  let { title, rows, format = {}, emptyLabel = 'No matching records in range.', emptyValueLabel = '(empty)' }: Props = $props();
  let activeIdx = $state<number | null>(null);

  const PALETTE = ['#3b82f6', '#10b981', '#f59e0b', '#8b5cf6', '#06b6d4', '#f43f5e'];
  const radius = 44;
  const circumference = 2 * Math.PI * radius;

  const computed = $derived.by(() => {
    const mags = rows.map((r) => Math.max(0, exactToPlotMagnitude(r.rawValue)));
    const sum = mags.reduce((acc, v) => acc + v, 0);
    if (sum <= 0) return { sum: 0, segments: [] as Array<{ row: ChartSeriesRow; color: string; pct: number; dashArray: string; dashOffset: number }> };
    let offset = 0;
    const gap = rows.length > 1 ? 2.5 : 0;
    const segments = rows.map((row, idx) => {
      const frac = mags[idx] / sum;
      const len = frac * circumference;
      const visibleLen = Math.max(0, len - gap);
      const seg = {
        row,
        color: PALETTE[idx % PALETTE.length],
        pct: Math.round(frac * 100),
        dashArray: `${visibleLen} ${circumference - visibleLen}`,
        dashOffset: -offset,
      };
      offset += len;
      return seg;
    });
    return { sum, segments };
  });

  const activeSeg = $derived(activeIdx !== null ? computed.segments[activeIdx] ?? null : null);
  const totalDisplay = $derived.by(() => {
    const count = rows.length;
    if (format.format === 'currency') return `${count}`;
    const totalSum = computed.sum;
    return Number.isInteger(totalSum) ? String(totalSum) : totalSum.toFixed(1);
  });
</script>

<div class="flex h-full min-w-0 flex-col rounded-2xl border border-border/80 bg-card p-5 hydro-card">
  <div class="mb-4 flex items-center justify-between gap-2">
    <h3 class="text-sm font-medium text-foreground">{title}</h3>
    {#if computed.segments.length > 0}
      <span class="inline-flex items-center rounded-full bg-muted/65 px-2 py-0.5 text-[11px] font-medium text-muted-foreground tabular-nums">
        {rows.length}
      </span>
    {/if}
  </div>

  {#if rows.length === 0 || computed.segments.length === 0}
    <div class="flex flex-1 items-center justify-center py-12 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    <div class="flex flex-1 flex-col items-center gap-5 sm:flex-row">
      <div class="relative size-40 shrink-0">
        <svg viewBox="0 0 120 120" class="size-full" role="img" aria-label={title}>
          <circle cx="60" cy="60" r={radius} fill="none" stroke="currentColor" class="text-muted/35" stroke-width="14" />
          <g transform="rotate(-90 60 60)">
            {#each computed.segments as seg, idx (seg.row.label + '-' + idx)}
              {@const isActive = activeIdx === idx}
              <circle
                cx="60"
                cy="60"
                r={radius}
                fill="none"
                stroke={seg.color}
                stroke-width={isActive ? 17 : 14}
                stroke-linecap="round"
                stroke-dasharray={seg.dashArray}
                stroke-dashoffset={seg.dashOffset}
                class="cursor-pointer transition-all duration-150 focus-visible:outline-none {activeIdx !== null && !isActive ? 'opacity-35' : 'opacity-100'}"
                role="button"
                tabindex="0"
                aria-label="{seg.row.label || emptyValueLabel}: {formatExactDecimal(seg.row.rawValue, format)} ({seg.pct}%)"
                onmouseenter={() => { activeIdx = idx; }}
                onmouseleave={() => { activeIdx = null; }}
                onfocus={() => { activeIdx = idx; }}
                onblur={() => { activeIdx = null; }}
              >
                <title>{seg.row.label}: {formatExactDecimal(seg.row.rawValue, format)} ({seg.pct}%)</title>
              </circle>
            {/each}
          </g>
        </svg>
        <div class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center px-4 text-center" aria-live="polite">
          {#if activeSeg}
            <span class="text-base font-semibold leading-none tracking-tight text-foreground tabular-nums truncate max-w-full">
              {formatExactDecimal(activeSeg.row.rawValue, format)}
            </span>
            <span class="mt-1 text-[10px] font-medium text-muted-foreground tabular-nums truncate max-w-full">
              {activeSeg.pct}% · {activeSeg.row.label || emptyValueLabel}
            </span>
          {:else}
            <span class="text-xl font-semibold leading-none tracking-tight text-foreground tabular-nums">{totalDisplay}</span>
          {/if}
        </div>
      </div>

      <div class="flex w-full min-w-0 flex-1 flex-col gap-1.5 text-xs">
        {#each computed.segments as seg, idx (seg.row.label + '-' + idx)}
          {@const isActive = activeIdx === idx}
          <button
            type="button"
            class="flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-1.5 text-left transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/35 {isActive ? 'bg-muted/80' : 'hover:bg-muted/50'}"
            onmouseenter={() => { activeIdx = idx; }}
            onmouseleave={() => { activeIdx = null; }}
            onfocus={() => { activeIdx = idx; }}
            onblur={() => { activeIdx = null; }}
          >
            <span class="flex min-w-0 items-center gap-2">
              <span class="size-2.5 shrink-0 rounded-full" style="background-color: {seg.color};" aria-hidden="true"></span>
              <span class="truncate text-foreground">{seg.row.label || emptyValueLabel}</span>
            </span>
            <span class="flex shrink-0 items-center gap-2">
              <span class="rounded-full bg-muted/70 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground tabular-nums">
                {seg.pct}%
              </span>
              <span class="font-mono text-foreground tabular-nums">
                {formatExactDecimal(seg.row.rawValue, format)}
              </span>
            </span>
          </button>
        {/each}
      </div>
    </div>
  {/if}
</div>
