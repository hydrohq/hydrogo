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

  let activeIdx = $state<number | null>(null);

  const radius = 53;
  const strokeW = 16;
  const circumference = 2 * Math.PI * radius;

  const computed = $derived.by(() => {
    const total = slices.reduce((acc, s) => acc + Math.max(0, s.value), 0);
    if (total <= 0) return { total: 0, items: [] };
    let offset = 0;
    const positiveCount = slices.filter((s) => s.value > 0).length;
    const gap = positiveCount > 1 ? 4 : 0;
    const capTrim = positiveCount > 1 ? strokeW * 0.55 : 0;
    const items = slices.map((s) => {
      const val = Math.max(0, s.value);
      const frac = val / total;
      const pct = Math.round(frac * 100);
      const rawLen = frac * circumference;
      const canRound = val > 0 && rawLen > capTrim + gap + 4;
      const len = val > 0 ? Math.max(2, rawLen - gap - (canRound ? capTrim : 0)) : 0;
      const startPad = canRound ? (gap + capTrim) / 2 : gap / 2;
      const dashOffset = -(offset + startPad);
      offset += rawLen;
      return {
        ...s,
        pct,
        canRound,
        dashArray: `${len} ${Math.max(0, circumference - len)}`,
        dashOffset,
      };
    });
    return { total, items };
  });

  const activeSlice = $derived(activeIdx !== null ? computed.items[activeIdx] : null);
  const displayValue = $derived(
    activeSlice ? String(activeSlice.formattedValue ?? activeSlice.value) : centerValue
  );
  const displayLabel = $derived(activeSlice ? activeSlice.label : centerLabel);
</script>

<div class="hydro-card @container flex h-full flex-col rounded-2xl border border-border/80 bg-card">
  <div class="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border/70 px-4">
    <h3 class="truncate text-xs font-semibold text-foreground">{title}</h3>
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
                    stroke-width={activeIdx === idx ? strokeW + 2 : strokeW}
                    stroke-linecap={item.canRound ? 'round' : 'butt'}
                    stroke-dasharray={item.dashArray}
                    stroke-dashoffset={item.dashOffset}
                    opacity={activeIdx === null || activeIdx === idx ? 1 : 0.35}
                    class="transition-all cursor-pointer"
                    onmouseenter={() => { activeIdx = idx; }}
                    onmouseleave={() => { activeIdx = null; }}
                  >
                    <title>{item.label}: {item.formattedValue ?? item.value} ({item.pct}%)</title>
                  </circle>
                {/if}
              {/each}
            </g>
          </svg>
          <div aria-live="polite" class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center px-2">
            <span class="text-lg font-medium leading-none tracking-tight text-foreground tabular-nums truncate max-w-full">{displayValue}</span>
            <span class="mt-1 text-[10px] text-muted-foreground truncate max-w-full">{displayLabel}</span>
          </div>
        </div>

        <div class="flex min-w-0 flex-1 flex-col gap-1.5 text-xs">
          {#each computed.items as item, idx (item.label + '-' + idx)}
            <button
              type="button"
              onmouseenter={() => { activeIdx = idx; }}
              onmouseleave={() => { activeIdx = null; }}
              onfocus={() => { activeIdx = idx; }}
              onblur={() => { activeIdx = null; }}
              class="flex w-full items-center justify-between gap-2 rounded px-1.5 py-0.5 text-left transition-colors cursor-pointer focus:outline-none focus:ring-1 focus:ring-ring {activeIdx === idx ? 'bg-muted/60' : 'hover:bg-muted/40'}"
            >
              <span class="flex min-w-0 items-center gap-1.5">
                <span class="size-2 shrink-0 rounded-full" style="background-color: {item.color};"></span>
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
