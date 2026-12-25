<script lang="ts" module>
  let lineChartUid = 0;
</script>

<script lang="ts">
  import { exactToPlotMagnitude, formatExactDecimal, type FormatExactOptions } from '$lib/formatExactDecimal';
  import type { ChartSeriesRow } from './BarChart.svelte';

  interface Props {
    title: string;
    rows: ChartSeriesRow[];
    format?: FormatExactOptions;
    emptyLabel?: string;
  }

  const gradId = `hydro-lc-${++lineChartUid}`;

  let { title, rows, format = {}, emptyLabel = 'No matching records in range.' }: Props = $props();
  let activeIdx = $state<number | null>(null);

  const width = 480;
  const height = 200;
  const padX = 28;
  const padTop = 22;
  const padBottom = 18;

  const points = $derived.by(() => {
    if (rows.length === 0) return [] as Array<{ x: number; y: number; row: ChartSeriesRow }>;
    const vals = rows.map((r) => exactToPlotMagnitude(r.rawValue));
    const minV = Math.min(0, ...vals);
    const maxV = Math.max(1, ...vals);
    const span = maxV - minV || 1;
    const innerW = width - padX * 2;
    const innerH = height - padTop - padBottom;
    return rows.map((row, idx) => {
      const ratioX = rows.length === 1 ? 0.5 : idx / (rows.length - 1);
      const ratioY = (vals[idx] - minV) / span;
      return {
        x: Math.round(padX + ratioX * innerW),
        y: Math.round(padTop + innerH - ratioY * innerH),
        row,
      };
    });
  });

  const linePath = $derived.by(() => {
    if (points.length === 0) return '';
    if (points.length === 1) return `M ${points[0].x} ${points[0].y}`;
    let d = `M ${points[0].x} ${points[0].y}`;
    for (let i = 1; i < points.length; i++) {
      const prev = points[i - 1];
      const curr = points[i];
      const cx = (prev.x + curr.x) / 2;
      d += ` C ${cx} ${prev.y}, ${cx} ${curr.y}, ${curr.x} ${curr.y}`;
    }
    return d;
  });

  const areaPath = $derived.by(() => {
    if (points.length < 2) return '';
    const first = points[0];
    const last = points[points.length - 1];
    const baseY = height - padBottom;
    return `${linePath} L ${last.x} ${baseY} L ${first.x} ${baseY} Z`;
  });

  function shouldShowLabel(idx: number, total: number): boolean {
    if (total <= 5) return true;
    if (idx === 0 || idx === total - 1) return true;
    const step = Math.ceil(total / 5);
    if (idx % step !== 0) return false;
    return total - 1 - idx >= Math.ceil(step * 0.6);
  }
</script>

<div class="flex h-full min-w-0 flex-col rounded-2xl border border-border/80 bg-card p-5 hydro-card">
  <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
    <h3 class="text-sm font-medium text-foreground">{title}</h3>
    {#if activeIdx !== null && points[activeIdx]}
      <span
        aria-live="polite"
        class="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-popover/95 px-2.5 py-0.5 text-[11px] font-medium text-foreground shadow-sm tabular-nums"
      >
        <span class="size-1.5 rounded-full bg-blue-500" aria-hidden="true"></span>
        <span>{points[activeIdx].row.label}:</span>
        <span class="font-mono">{formatExactDecimal(points[activeIdx].row.rawValue, format)}</span>
      </span>
    {/if}
  </div>

  {#if rows.length === 0}
    <div class="flex flex-1 items-center justify-center py-12 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    {@const midY = Math.round(padTop + (height - padTop - padBottom) / 2)}
    {@const baseY = height - padBottom}
    <svg viewBox="0 0 {width} {height + 16}" class="h-56 w-full" role="img" aria-label={title}>
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stop-color="#3b82f6" stop-opacity="0.28" />
          <stop offset="100%" stop-color="#3b82f6" stop-opacity="0" />
        </linearGradient>
      </defs>

      <line x1={padX} y1={padTop} x2={width - padX} y2={padTop} stroke="currentColor" class="text-border/45" stroke-width="1" stroke-dasharray="3 4" />
      <line x1={padX} y1={midY} x2={width - padX} y2={midY} stroke="currentColor" class="text-border/45" stroke-width="1" stroke-dasharray="3 4" />
      <line x1={padX} y1={baseY} x2={width - padX} y2={baseY} stroke="currentColor" class="text-border/80" stroke-width="1" />

      {#if areaPath}
        <path d={areaPath} fill="url(#{gradId})" />
      {/if}
      {#if points.length > 1}
        <path d={linePath} fill="none" stroke="#3b82f6" stroke-width="2.5" stroke-linejoin="round" stroke-linecap="round" />
      {/if}

      {#each points as pt, idx (pt.row.label + '-' + idx)}
        {@const isActive = activeIdx === idx}
        <g
          role="button"
          tabindex="0"
          aria-label="{pt.row.label}: {formatExactDecimal(pt.row.rawValue, format)}"
          class="cursor-pointer focus-visible:outline-none"
          onmouseenter={() => { activeIdx = idx; }}
          onmouseleave={() => { activeIdx = null; }}
          onfocus={() => { activeIdx = idx; }}
          onblur={() => { activeIdx = null; }}
        >
          <title>{pt.row.label}: {formatExactDecimal(pt.row.rawValue, format)}</title>
          {#if isActive}
            <line
              x1={pt.x}
              y1={padTop}
              x2={pt.x}
              y2={baseY}
              stroke="#3b82f6"
              stroke-opacity="0.35"
              stroke-width="1"
              stroke-dasharray="2 3"
            />
            <circle cx={pt.x} cy={pt.y} r="9" fill="#3b82f6" fill-opacity="0.18" />
          {/if}
          <circle
            cx={pt.x}
            cy={pt.y}
            r={isActive ? 5 : 3.5}
            class="fill-card transition-all duration-150"
            stroke="#3b82f6"
            stroke-width={isActive ? 2.5 : 2}
          />
          {#if shouldShowLabel(idx, points.length)}
            <text
              x={pt.x}
              y={height + 6}
              text-anchor={idx === 0 && points.length > 1 ? 'start' : idx === points.length - 1 && points.length > 1 ? 'end' : 'middle'}
              class="text-[11px] tabular-nums {isActive ? 'fill-foreground font-medium' : 'fill-muted-foreground'}"
            >
              {pt.row.label.length > 10 ? `${pt.row.label.slice(0, 10)}` : pt.row.label}
            </text>
          {/if}
        </g>
      {/each}
    </svg>
  {/if}
</div>
