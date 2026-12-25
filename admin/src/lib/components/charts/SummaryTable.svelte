<script lang="ts">
  import { exactToPlotMagnitude, formatExactDecimal, type FormatExactOptions } from '$lib/formatExactDecimal';
  import type { ChartSeriesRow } from './BarChart.svelte';

  interface Props {
    title: string;
    rows: ChartSeriesRow[];
    format?: FormatExactOptions;
    groupLabel?: string;
    valueLabel?: string;
    countLabel?: string;
    emptyLabel?: string;
    emptyValueLabel?: string;
  }

  let {
    title,
    rows,
    format = {},
    groupLabel = 'Group',
    valueLabel = 'Value',
    countLabel = 'Records',
    emptyLabel = 'No matching records in range.',
    emptyValueLabel = '(empty)',
  }: Props = $props();

  const maxMag = $derived(Math.max(1, ...rows.map((r) => Math.max(0, exactToPlotMagnitude(r.rawValue)))));
</script>

<div class="flex h-full min-w-0 flex-col rounded-2xl border border-border/80 bg-card p-5 hydro-card">
  <div class="mb-4 flex items-center justify-between gap-2">
    <h3 class="text-sm font-medium text-foreground">{title}</h3>
    {#if rows.length > 0}
      <span class="inline-flex items-center rounded-full bg-muted/65 px-2 py-0.5 text-[11px] font-medium text-muted-foreground tabular-nums">
        {rows.length}
      </span>
    {/if}
  </div>

  {#if rows.length === 0}
    <div class="flex flex-1 items-center justify-center py-10 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    <div class="overflow-x-auto">
      <table class="w-full text-left text-xs">
        <thead>
          <tr class="border-b border-border/70 text-muted-foreground">
            <th class="pb-2.5 pr-3 font-medium">{groupLabel}</th>
            <th class="pb-2.5 pr-3 text-right font-medium">{countLabel}</th>
            <th class="pb-2.5 text-right font-medium">{valueLabel}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border/50">
          {#each rows as row, idx (row.label + '-' + idx)}
            {@const pct = Math.min(100, Math.max(4, Math.round((Math.max(0, exactToPlotMagnitude(row.rawValue)) / maxMag) * 100)))}
            <tr class="transition-colors hover:bg-muted/40">
              <td class="py-2.5 pr-3">
                <div class="font-medium text-foreground">{row.label || emptyValueLabel}</div>
                <div class="mt-1.5 h-1.5 w-full max-w-[160px] overflow-hidden rounded-full bg-muted/70" aria-hidden="true">
                  <div
                    class="h-full rounded-full bg-gradient-to-r from-blue-500 to-cyan-400"
                    style="width: {pct}%;"
                  ></div>
                </div>
              </td>
              <td class="py-2.5 pr-3 text-right text-muted-foreground tabular-nums align-top">{row.count ?? 0}</td>
              <td class="py-2.5 text-right font-mono font-medium text-foreground tabular-nums align-top">
                {formatExactDecimal(row.rawValue, format)}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</div>
