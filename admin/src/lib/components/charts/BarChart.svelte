<script lang="ts" module>
  let barChartUid = 0;
</script>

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

  const GRADIENTS = [
    { top: '#60a5fa', bottom: '#2563eb' },
    { top: '#34d399', bottom: '#059669' },
    { top: '#fbbf24', bottom: '#d97706' },
    { top: '#a78bfa', bottom: '#7c3aed' },
    { top: '#22d3ee', bottom: '#0891b2' },
    { top: '#fb7185', bottom: '#e11d48' },
  ];

  const gradPrefix = `hydro-bc-${++barChartUid}`;

  let { title, rows, format = {}, emptyLabel = 'No matching records in range.' }: Props = $props();
  let activeIdx = $state<number | null>(null);

  const magnitudes = $derived(rows.map((r) => Math.max(0, exactToPlotMagnitude(r.rawValue))));
  const maxVal = $derived(Math.max(1, ...magnitudes));
</script>

<div class="flex h-full min-w-0 flex-col rounded-2xl border border-border/80 bg-card p-5 hydro-card">
  <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
    <h3 class="text-sm font-medium text-foreground">{title}</h3>
    {#if activeIdx !== null && rows[activeIdx]}
      <span
        aria-live="polite"
        class="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-popover/95 px-2.5 py-0.5 text-[11px] font-medium text-foreground shadow-sm tabular-nums"
      >
        <span
          class="size-1.5 rounded-full"
          style="background-color: {GRADIENTS[activeIdx % GRADIENTS.length].top};"
          aria-hidden="true"
        ></span>
        <span>{rows[activeIdx].label}:</span>
        <span class="font-mono">{formatExactDecimal(rows[activeIdx].rawValue, format)}</span>
      </span>
    {/if}
  </div>

  {#if rows.length === 0}
    <div class="flex flex-1 items-center justify-center py-12 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    {@const count = rows.length}
    {@const width = Math.max(480, count * 68)}
    {@const topPad = 24}
    {@const height = 200}
    {@const plotH = height - topPad}
    {@const step = (width - 32) / count}
    {@const barW = Math.max(20, Math.min(54, Math.floor(step * 0.56)))}
    <div class="w-full overflow-x-auto">
      <svg
        viewBox="0 0 {width} {height + 28}"
        class="h-56 w-full min-w-[260px]"
        role="img"
        aria-label={title}
      >
        <defs>
          {#each GRADIENTS as g, gIdx (gIdx)}
            <linearGradient id="{gradPrefix}-{gIdx}" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color={g.top} stop-opacity="0.98" />
              <stop offset="100%" stop-color={g.bottom} stop-opacity="0.82" />
            </linearGradient>
          {/each}
        </defs>

        <line x1="16" y1={topPad} x2={width - 16} y2={topPad} stroke="currentColor" class="text-border/45" stroke-width="1" stroke-dasharray="3 4" />
        <line x1="16" y1={Math.round(topPad + plotH / 2)} x2={width - 16} y2={Math.round(topPad + plotH / 2)} stroke="currentColor" class="text-border/45" stroke-width="1" stroke-dasharray="3 4" />
        <line x1="16" y1={height} x2={width - 16} y2={height} stroke="currentColor" class="text-border/80" stroke-width="1" />

        {#each rows as row, idx (row.label + '-' + idx)}
          {@const mag = magnitudes[idx] ?? 0}
          {@const barH = Math.max(6, Math.round((mag / maxVal) * (plotH - 8)))}
          {@const x = Math.round(16 + idx * step + (step - barW) / 2)}
          {@const y = height - barH}
          {@const isActive = activeIdx === idx}
          {@const showValue = count <= 6 || isActive}
          {@const gradIdx = idx % GRADIENTS.length}
          <g
            role="button"
            tabindex="0"
            aria-label="{row.label}: {formatExactDecimal(row.rawValue, format)}"
            class="cursor-pointer focus-visible:outline-none"
            onmouseenter={() => { activeIdx = idx; }}
            onmouseleave={() => { activeIdx = null; }}
            onfocus={() => { activeIdx = idx; }}
            onblur={() => { activeIdx = null; }}
          >
            <title>{row.label}: {formatExactDecimal(row.rawValue, format)}</title>
            <!-- Capsule background track -->
            <rect
              {x}
              y={topPad}
              width={barW}
              height={plotH}
              rx={Math.min(10, Math.floor(barW / 2))}
              class="fill-muted/45 transition-colors {isActive ? 'fill-muted/75' : ''}"
            />
            <!-- Gradient capsule bar -->
            <rect
              {x}
              {y}
              width={barW}
              height={barH}
              rx={Math.min(10, Math.floor(barW / 2))}
              fill="url(#{gradPrefix}-{gradIdx})"
              class="transition-all duration-150 {activeIdx !== null && !isActive ? 'opacity-50' : 'opacity-100'}"
            />
            {#if showValue}
              <text
                x={x + barW / 2}
                y={Math.max(12, y - 6)}
                text-anchor="middle"
                class="text-[10px] font-medium tabular-nums {isActive ? 'fill-foreground' : 'fill-muted-foreground'}"
              >
                {formatExactDecimal(row.rawValue, format)}
              </text>
            {/if}
            <text
              x={x + barW / 2}
              y={height + 18}
              text-anchor="middle"
              class="text-[11px] {isActive ? 'fill-foreground font-medium' : 'fill-muted-foreground'}"
            >
              {row.label.length > 12 ? `${row.label.slice(0, 11)}…` : row.label}
            </text>
          </g>
        {/each}
      </svg>
    </div>
  {/if}
</div>
