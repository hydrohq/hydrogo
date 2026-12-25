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

<div class="flex h-full min-w-0 flex-col justify-between gap-3 rounded-2xl border border-border/80 bg-card p-5 hydro-card transition-colors hover:border-foreground/15">
  <div class="flex items-center gap-2 min-w-0">
    <span class="size-2 shrink-0 rounded-full bg-blue-500 shadow-[0_0_8px_rgba(59,130,246,0.55)]" aria-hidden="true"></span>
    <span class="truncate text-xs font-medium text-muted-foreground">{title}</span>
  </div>
  <div class="text-2xl sm:text-3xl font-semibold tracking-tight text-foreground tabular-nums truncate" data-testid="kpi-value">
    {formatted}
  </div>
  {#if subtitle}
    <div>
      <span class="inline-flex w-fit max-w-full items-center rounded-full bg-muted/65 px-2.5 py-0.5 text-[11px] font-medium text-muted-foreground tabular-nums truncate">
        {subtitle}
      </span>
    </div>
  {/if}
</div>
