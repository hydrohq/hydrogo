<script lang="ts">
  import { exactToPlotMagnitude, formatExactDecimal, type FormatExactOptions } from '$lib/formatExactDecimal';

  export interface ChartSeriesRow {
    label: string;
    rawValue: string;
    count?: number;
  }

  interface Props {
    title: string;
    rows: ChartSeriesRow[];
    format?: FormatExactOptions;
    emptyLabel?: string;
  }

  let { title, rows, format = {}, emptyLabel = 'No matching records in range.' }: Props = $props();
  let hoveredIdx = $state<number | null>(null);

  const magnitudes = $derived(rows.map((r) => Math.max(0, exactToPlotMagnitude(r.rawValue))));
  const maxVal = $derived(Math.max(1, ...magnitudes));
</script>

<div class="flex h-full flex-col rounded-lg border border-border bg-card p-4">
  <div class="mb-3 flex items-center justify-between gap-2">
    <h3 class="text-xs font-medium text-foreground">{title}</h3>
    {#if hoveredIdx !== null && rows[hoveredIdx]}
      <span class="rounded bg-muted px-2 py-0.5 text-xs font-mono text-foreground tabular-nums">
        {rows[hoveredIdx].label}: {formatExactDecimal(rows[hoveredIdx].rawValue, format)}
      </span>
    {/if}
  </div>

  {#if rows.length === 0}
    <div class="flex flex-1 items-center justify-center py-10 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    {@const count = rows.length}
    {@const width = Math.max(320, count * 52)}
    {@const height = 180}
    {@const barW = Math.max(14, Math.min(36, Math.floor((width - 24) / count) - 10))}
    {@const step = (width - 16) / count}
    <div class="w-full overflow-x-auto">
      <svg
        viewBox="0 0 {width} {height + 28}"
        class="h-52 w-full min-w-[280px]"
        role="img"
        aria-label={title}
      >
        <line x1="8" y1="12" x2={width - 8} y2="12" stroke="currentColor" class="text-border/50" stroke-width="1" />
        <line x1="8" y1={Math.round(height / 2)} x2={width - 8} y2={Math.round(height / 2)} stroke="currentColor" class="text-border/50" stroke-width="1" />
        <line x1="8" y1={height} x2={width - 8} y2={height} stroke="currentColor" class="text-border" stroke-width="1" />
        {#each rows as row, idx (row.label + '-' + idx)}
          {@const mag = magnitudes[idx] ?? 0}
          {@const barH = Math.max(2, Math.round((mag / maxVal) * (height - 20)))}
          {@const x = Math.round(8 + idx * step + (step - barW) / 2)}
          {@const y = height - barH}
          <g
            role="group"
            aria-label={row.label}
            onmouseenter={() => { hoveredIdx = idx; }}
            onmouseleave={() => { hoveredIdx = null; }}
          >
            <title>{row.label}: {formatExactDecimal(row.rawValue, format)}</title>
            <rect
              {x}
              {y}
              width={barW}
              height={barH}
              rx="4"
              class="transition-opacity cursor-pointer {hoveredIdx === idx ? 'fill-primary opacity-100' : 'fill-primary/80 hover:opacity-100'}"
            />
            <text
              x={x + barW / 2}
              y={height + 16}
              text-anchor="middle"
              class="fill-muted-foreground text-[10px]"
            >
              {row.label.length > 10 ? `${row.label.slice(0, 9)}…` : row.label}
            </text>
          </g>
        {/each}
      </svg>
    </div>
  {/if}
</div>
