<script lang="ts">
  import { exactToPlotMagnitude, formatExactDecimal, type FormatExactOptions } from '$lib/formatExactDecimal';
  import type { ChartSeriesRow } from './BarChart.svelte';

  interface Props {
    title: string;
    rows: ChartSeriesRow[];
    format?: FormatExactOptions;
    emptyLabel?: string;
  }

  let { title, rows, format = {}, emptyLabel = 'No matching records in range.' }: Props = $props();

  const PALETTE = ['#2563eb', '#059669', '#d97706', '#dc2626', '#4f46e5', '#0d9488'];
  const radius = 44;
  const circumference = 2 * Math.PI * radius;

  const segments = $derived.by(() => {
    const mags = rows.map((r) => Math.max(0, exactToPlotMagnitude(r.rawValue)));
    const sum = mags.reduce((acc, v) => acc + v, 0);
    if (sum <= 0) return [];
    let offset = 0;
    return rows.map((row, idx) => {
      const frac = mags[idx] / sum;
      const len = frac * circumference;
      const seg = {
        row,
        color: PALETTE[idx % PALETTE.length],
        dashArray: `${len} ${circumference - len}`,
        dashOffset: -offset,
      };
      offset += len;
      return seg;
    });
  });
</script>

<div class="flex h-full flex-col rounded-lg border border-border bg-card p-4">
  <h3 class="mb-3 text-xs font-medium text-foreground">{title}</h3>

  {#if rows.length === 0 || segments.length === 0}
    <div class="flex flex-1 items-center justify-center py-10 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    <div class="flex flex-col items-center gap-4 sm:flex-row">
      <div class="relative size-36 shrink-0">
        <svg viewBox="0 0 120 120" class="size-full" role="img" aria-label={title}>
          <circle cx="60" cy="60" r={radius} fill="none" stroke="currentColor" class="text-muted/35" stroke-width="16" />
          <g transform="rotate(-90 60 60)">
            {#each segments as seg, idx (seg.row.label + '-' + idx)}
              <circle
                cx="60"
                cy="60"
                r={radius}
                fill="none"
                stroke={seg.color}
                stroke-width="16"
                stroke-dasharray={seg.dashArray}
                stroke-dashoffset={seg.dashOffset}
              >
                <title>{seg.row.label}: {formatExactDecimal(seg.row.rawValue, format)}</title>
              </circle>
            {/each}
          </g>
        </svg>
        <div class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center">
          <span class="text-sm font-medium text-foreground tabular-nums">{rows.length}</span>
        </div>
      </div>

      <div class="flex min-w-0 flex-1 flex-col gap-1.5 text-xs">
        {#each segments as seg, idx (seg.row.label + '-' + idx)}
          <div class="flex items-center justify-between gap-2">
            <span class="flex min-w-0 items-center gap-2">
              <span class="size-2.5 shrink-0 rounded-full" style="background-color: {seg.color};"></span>
              <span class="truncate text-foreground">{seg.row.label || '(empty)'}</span>
            </span>
            <span class="shrink-0 font-mono text-muted-foreground tabular-nums">
              {formatExactDecimal(seg.row.rawValue, format)}
            </span>
          </div>
        {/each}
      </div>
    </div>
  {/if}
</div>
