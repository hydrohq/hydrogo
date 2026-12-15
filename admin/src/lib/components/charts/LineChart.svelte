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
  let hoveredIdx = $state<number | null>(null);

  const width = 460;
  const height = 180;
  const padX = 18;
  const padY = 16;

  const points = $derived.by(() => {
    if (rows.length === 0) return [] as Array<{ x: number; y: number; row: ChartSeriesRow }>;
    const vals = rows.map((r) => exactToPlotMagnitude(r.rawValue));
    const minV = Math.min(0, ...vals);
    const maxV = Math.max(1, ...vals);
    const span = maxV - minV || 1;
    const innerW = width - padX * 2;
    const innerH = height - padY * 2;
    return rows.map((row, idx) => {
      const ratioX = rows.length === 1 ? 0.5 : idx / (rows.length - 1);
      const ratioY = (vals[idx] - minV) / span;
      return {
        x: Math.round(padX + ratioX * innerW),
        y: Math.round(padY + innerH - ratioY * innerH),
        row,
      };
    });
  });

  const polylinePoints = $derived(points.map((p) => `${p.x},${p.y}`).join(' '));
  const areaPath = $derived.by(() => {
    if (points.length === 0) return '';
    const first = points[0];
    const last = points[points.length - 1];
    return `M ${first.x} ${height - padY} L ${points.map((p) => `${p.x} ${p.y}`).join(' L ')} L ${last.x} ${height - padY} Z`;
  });
</script>

<div class="flex h-full flex-col rounded-lg border border-border bg-card p-4">
  <div class="mb-3 flex items-center justify-between gap-2">
    <h3 class="text-xs font-medium text-foreground">{title}</h3>
    {#if hoveredIdx !== null && points[hoveredIdx]}
      <span class="rounded bg-muted px-2 py-0.5 text-xs font-mono text-foreground tabular-nums">
        {points[hoveredIdx].row.label}: {formatExactDecimal(points[hoveredIdx].row.rawValue, format)}
      </span>
    {/if}
  </div>

  {#if rows.length === 0}
    <div class="flex flex-1 items-center justify-center py-10 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    <svg viewBox="0 0 {width} {height + 24}" class="h-52 w-full" role="img" aria-label={title}>
      <line x1={padX} y1={padY} x2={width - padX} y2={padY} stroke="currentColor" class="text-border/50" stroke-width="1" />
      <line x1={padX} y1={Math.round(padY + (height - padY * 2) / 2)} x2={width - padX} y2={Math.round(padY + (height - padY * 2) / 2)} stroke="currentColor" class="text-border/50" stroke-width="1" />
      <line x1={padX} y1={height - padY} x2={width - padX} y2={height - padY} stroke="currentColor" class="text-border" stroke-width="1" />
      {#if areaPath}
        <path d={areaPath} class="fill-primary/10" />
      {/if}
      {#if points.length > 1}
        <polyline fill="none" stroke="currentColor" stroke-width="2.5" stroke-linejoin="round" stroke-linecap="round" class="text-primary" points={polylinePoints} />
      {/if}
      {#each points as pt, idx (pt.row.label + '-' + idx)}
        <g
          role="group"
          aria-label={pt.row.label}
          onmouseenter={() => { hoveredIdx = idx; }}
          onmouseleave={() => { hoveredIdx = null; }}
        >
          <title>{pt.row.label}: {formatExactDecimal(pt.row.rawValue, format)}</title>
          <circle
            cx={pt.x}
            cy={pt.y}
            r={hoveredIdx === idx ? 5 : 3.5}
            class="fill-primary stroke-card cursor-pointer"
            stroke-width="1.5"
          />
          {#if idx === 0 || idx === points.length - 1 || points.length <= 6}
            <text x={pt.x} y={height + 10} text-anchor="middle" class="fill-muted-foreground text-[10px]">
              {pt.row.label.length > 10 ? `${pt.row.label.slice(0, 9)}…` : pt.row.label}
            </text>
          {/if}
        </g>
      {/each}
    </svg>
  {/if}
</div>
