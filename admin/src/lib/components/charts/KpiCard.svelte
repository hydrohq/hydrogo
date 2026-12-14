<script lang="ts">
  import { formatExactDecimal, type FormatExactOptions } from '$lib/formatExactDecimal';

  interface Props {
    title: string;
    value: string | number;
    subtitle?: string;
    format?: FormatExactOptions;
  }

  let { title, value, subtitle = '', format = {} }: Props = $props();
  const formatted = $derived(formatExactDecimal(value, format));
</script>

<div class="flex h-full flex-col justify-between rounded-xl border border-border bg-card p-4 shadow-xs">
  <div class="text-xs font-medium text-muted-foreground">{title}</div>
  <div class="mt-2 text-2xl font-semibold tracking-tight text-foreground tabular-nums" data-testid="kpi-value">
    {formatted}
  </div>
  {#if subtitle}
    <div class="mt-1.5 text-xs text-muted-foreground tabular-nums">{subtitle}</div>
  {/if}
</div>
