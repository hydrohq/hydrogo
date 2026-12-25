<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  export interface DonutSliceItem {
    label: string;
    value: number;
    formattedValue?: string;
    color: string;
  }

  interface Props {
    title: string;
    centerValue: string;
    centerLabel: string;
    slices: DonutSliceItem[];
    actionLabel?: string;
    actionHref?: string;
    emptyLabel?: string;
  }

  let {
    title,
    centerValue,
    centerLabel,
    slices,
    actionLabel,
    actionHref,
    emptyLabel,
  }: Props = $props();

  let hoveredIdx = $state<number | null>(null);

  const radius = 53;
  const strokeW = 18;
  const circumference = 2 * Math.PI * radius;

  const computed = $derived.by(() => {
    const total = slices.reduce((acc, s) => acc + Math.max(0, s.value), 0);
    if (total <= 0) return { total: 0, items: [] };
    let offset = 0;
    const gap = slices.filter((s) => s.value > 0).length > 1 ? 2.5 : 0;
    const items = slices.map((s) => {
      const val = Math.max(0, s.value);
      const frac = val / total;
      const pct = Math.round(frac * 100);
      const len = Math.max(0, frac * circumference - (val > 0 ? gap : 0));
      const dashOffset = -offset;
      offset += frac * circumference;
      return {
        ...s,
        pct,
        dashArray: `${len} ${Math.max(0, circumference - len)}`,
        dashOffset,
      };
    });
    return { total, items };
  });
</script>

<div class="@container flex h-full flex-col rounded-lg border border-border bg-card">
  <div class="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border px-4">
    <h3 class="truncate text-xs font-medium text-foreground">{title}</h3>
    {#if actionLabel && actionHref}
      <button
        type="button"
        onclick={() => router.navigate(actionHref!)}
        class="shrink-0 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
      >
        {actionLabel} →
      </button>
    {/if}
  </div>

  <div class="flex flex-1 items-center p-3.5">
    {#if computed.total <= 0}
      <div class="flex flex-1 items-center justify-center py-8 text-xs text-muted-foreground">{emptyLabel ?? t('dashboard.studio.noItems')}</div>
    {:else}
      <div class="flex w-full flex-col items-center gap-3.5 @[20rem]:flex-row">
        <div class="relative size-28 shrink-0">
          <svg viewBox="0 0 128 128" class="size-full" role="img" aria-label={title}>
            <circle cx="64" cy="64" r={radius} fill="none" stroke="currentColor" class="text-muted/35" stroke-width={strokeW} />
            <g transform="rotate(-90 64 64)">
              {#each computed.items as item, idx (item.label + '-' + idx)}
                {#if item.value > 0}
                  <circle
                    role="img"
                    aria-label="{item.label}: {item.formattedValue ?? item.value}"
                    cx="64"
                    cy="64"
                    r={radius}
                    fill="none"
                    stroke={item.color}
                    stroke-width={strokeW}
                    stroke-dasharray={item.dashArray}
                    stroke-dashoffset={item.dashOffset}
                    opacity={hoveredIdx === null || hoveredIdx === idx ? 1 : 0.35}
                    class="transition-opacity cursor-pointer"
                    onmouseenter={() => { hoveredIdx = idx; }}
                    onmouseleave={() => { hoveredIdx = null; }}
                  >
                    <title>{item.label}: {item.formattedValue ?? item.value} ({item.pct}%)</title>
                  </circle>
                {/if}
              {/each}
            </g>
          </svg>
          <div class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center">
            <span class="text-lg font-medium leading-none tracking-tight text-foreground tabular-nums">{centerValue}</span>
            <span class="mt-1 text-[10px] text-muted-foreground">{centerLabel}</span>
          </div>
        </div>

        <div class="flex min-w-0 flex-1 flex-col gap-2 text-xs">
          {#each computed.items as item, idx (item.label + '-' + idx)}
            <button
              type="button"
              onmouseenter={() => { hoveredIdx = idx; }}
              onmouseleave={() => { hoveredIdx = null; }}
              class="flex w-full items-center justify-between gap-2 rounded px-1 py-0.5 text-left transition-colors hover:bg-muted/40"
            >
              <span class="flex min-w-0 items-center gap-1.5">
                <span class="size-2 shrink-0 rounded-[2px]" style="background-color: {item.color};"></span>
                <span class="truncate text-foreground/90">{item.label}</span>
              </span>
              <span class="flex shrink-0 items-center gap-1.5 tabular-nums">
                <span class="font-medium text-foreground">{item.formattedValue ?? item.value}</span>
                <span class="w-7 text-right text-muted-foreground">{item.pct}%</span>
              </span>
            </button>
          {/each}
        </div>
      </div>
    {/if}
  </div>
</div>
