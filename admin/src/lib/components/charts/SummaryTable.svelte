<script lang="ts">
  import { formatExactDecimal, type FormatExactOptions } from '$lib/formatExactDecimal';
  import type { ChartSeriesRow } from './BarChart.svelte';

  interface Props {
    title: string;
    rows: ChartSeriesRow[];
    format?: FormatExactOptions;
    groupLabel?: string;
    valueLabel?: string;
    countLabel?: string;
    emptyLabel?: string;
  }

  let {
    title,
    rows,
    format = {},
    groupLabel = 'Group',
    valueLabel = 'Value',
    countLabel = 'Records',
    emptyLabel = 'No matching records in range.',
  }: Props = $props();
</script>

<div class="flex h-full flex-col rounded-xl border border-border bg-card p-4 shadow-xs">
  <h3 class="mb-3 text-sm font-semibold text-foreground">{title}</h3>

  {#if rows.length === 0}
    <div class="flex flex-1 items-center justify-center py-8 text-xs text-muted-foreground">{emptyLabel}</div>
  {:else}
    <div class="overflow-x-auto">
      <table class="w-full text-left text-xs">
        <thead>
          <tr class="border-b border-border text-muted-foreground">
            <th class="pb-2 font-medium">{groupLabel}</th>
            <th class="pb-2 text-right font-medium">{countLabel}</th>
            <th class="pb-2 text-right font-medium">{valueLabel}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border/60">
          {#each rows as row, idx (row.label + '-' + idx)}
            <tr>
              <td class="py-2 pr-3 font-medium text-foreground">{row.label || '(empty)'}</td>
              <td class="py-2 pr-3 text-right text-muted-foreground tabular-nums">{row.count ?? 0}</td>
              <td class="py-2 text-right font-mono text-foreground tabular-nums">
                {formatExactDecimal(row.rawValue, format)}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</div>
