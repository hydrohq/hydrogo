<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  export interface ColumnBarItem {
    label: string;
    value: number;
    formattedValue?: string;
    highlight?: boolean;
  }

  interface Props {
    title: string;
    items: ColumnBarItem[];
    actionLabel?: string;
    actionHref?: string;
    formatTick?: (v: number) => string;
    emptyLabel?: string;
  }

  let {
    title,
    items,
    actionLabel,
    actionHref,
    formatTick = (v) => String(Math.round(v)),
    emptyLabel,
  }: Props = $props();

  let hoveredIdx = $state<number | null>(null);

  const W = 440;
  const H = 190;
  const padL = 44;
  const padR = 12;
  const padT = 12;
  const padB = 22;
  const innerW = W - padL - padR;
  const innerH = H - padT - padB;

  const maxY = $derived.by(() => {
    const peak = Math.max(1, ...items.map((d) => d.value));
    return Math.ceil(peak * 1.15);
  });

  const yTicks = $derived([0, maxY * 0.5, maxY]);
  const labelStride = $derived(Math.max(1, Math.ceil(items.length / 7)));
  const active = $derived(hoveredIdx !== null ? items[hoveredIdx] : null);
</script>

<div class="flex h-full flex-col rounded-lg border border-border bg-card">
  <div class="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border px-4">
    <h3 class="truncate text-xs font-medium text-foreground">{title}</h3>
    <div class="flex items-center gap-2.5 shrink-0">
      {#if active}
        <span class="hidden sm:inline rounded border border-border bg-popover px-2 py-0.5 text-[11px] font-medium text-popover-foreground tabular-nums">
          {active.label}: {active.formattedValue ?? formatTick(active.value)}
        </span>
      {/if}
      {#if actionLabel && actionHref}
        <button
          type="button"
          onclick={() => router.navigate(actionHref!)}
          class="text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
        >
          {actionLabel} →
        </button>
      {/if}
    </div>
  </div>

  <div class="flex flex-1 items-center p-4">
    {#if items.length === 0}
      <div class="flex flex-1 items-center justify-center py-8 text-xs text-muted-foreground">{emptyLabel ?? t('dashboard.studio.noItems')}</div>
    {:else}
      {@const step = innerW / items.length}
      {@const barW = Math.max(6, Math.min(26, step * 0.62))}
      <svg viewBox="0 0 {W} {H}" class="h-48 w-full overflow-visible" role="img" aria-label={title}>
        {#each yTicks as tv, i (i)}
          {@const ty = Math.round(padT + innerH - (tv / maxY) * innerH)}
          <line
            x1={padL}
            y1={ty}
            x2={W - padR}
            y2={ty}
            stroke="currentColor"
            class={i === 0 ? 'text-border' : 'text-border/60'}
            stroke-width="1"
          />
          <text x={padL - 8} y={ty + 3} text-anchor="end" class="fill-muted-foreground text-[10px] tabular-nums">
            {formatTick(tv)}
          </text>
        {/each}

        {#each items as item, idx (item.label + '-' + idx)}
          {@const barH = item.value > 0 ? Math.max(3, Math.round((item.value / maxY) * innerH)) : 2}
          {@const x = Math.round(padL + idx * step + (step - barW) / 2)}
          {@const y = Math.round(padT + innerH - barH)}
          <g
            role="group"
            aria-label={item.label}
            onmouseenter={() => { hoveredIdx = idx; }}
            onmouseleave={() => { hoveredIdx = null; }}
          >
            <title>{item.label}: {item.formattedValue ?? formatTick(item.value)}</title>
            <path
              d="M {x} {y + barH} L {x} {y + 3} Q {x} {y} {x + 3} {y} L {x + barW - 3} {y} Q {x + barW} {y} {x + barW} {y + 3} L {x + barW} {y + barH} Z"
              fill={item.highlight || hoveredIdx === idx ? '#3b82f6' : 'rgba(59, 130, 246, 0.8)'}
              class="transition-colors cursor-pointer"
            />
            {#if idx % labelStride === 0 || idx === items.length - 1}
              <text x={x + barW / 2} y={H - 4} text-anchor="middle" class="fill-muted-foreground text-[10px] tabular-nums">
                {item.label}
              </text>
            {/if}
          </g>
        {/each}
      </svg>
    {/if}
  </div>
</div>
