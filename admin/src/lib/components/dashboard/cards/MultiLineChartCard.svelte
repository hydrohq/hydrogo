<script lang="ts" module>
  let mlcGradSeq = 0;
</script>

<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  export interface MultiLinePoint {
    label: string;
    a: number;
    b: number;
    formattedA?: string;
    formattedB?: string;
  }

  interface Props {
    title: string;
    seriesALabel: string;
    seriesBLabel: string;
    points: MultiLinePoint[];
    rangeOptions?: Array<{ id: string; label: string }>;
    selectedRange?: string;
    onRangeChange?: (id: string) => void;
    actionLabel?: string;
    actionHref?: string;
    formatTick?: (v: number) => string;
    dualAxis?: boolean;
    formatTickB?: (v: number) => string;
    emptyLabel?: string;
  }

  let {
    title,
    seriesALabel,
    seriesBLabel,
    points,
    rangeOptions = [],
    selectedRange = '',
    onRangeChange,
    actionLabel,
    actionHref,
    formatTick = (v) => String(Math.round(v)),
    dualAxis = false,
    formatTickB = (v) => String(Math.round(v)),
    emptyLabel,
  }: Props = $props();

  const gradAId = `mlc-a-${++mlcGradSeq}`;
  const gradBId = `mlc-b-${mlcGradSeq}`;

  let activeIdx = $state<number | null>(null);
  let viewMode = $state<'chart' | 'table'>('chart');

  const W = 560;
  const H = 190;
  const padL = 48;
  const padR = $derived(dualAxis ? 34 : 14);
  const padT = 14;
  const padB = 24;
  const innerW = $derived(W - padL - padR);
  const innerH = H - padT - padB;

  const maxYA = $derived.by(() => {
    const peak = Math.max(1, ...points.flatMap((p) => (dualAxis ? [p.a] : [p.a, p.b])));
    return Math.ceil(peak * 1.15);
  });

  const maxYB = $derived.by(() => {
    if (!dualAxis) return maxYA;
    const peak = Math.max(1, ...points.map((p) => p.b));
    return Math.max(2, Math.ceil(peak * 1.15));
  });

  const plotted = $derived.by(() => {
    if (points.length === 0) return [];
    return points.map((p, idx) => {
      const rx = points.length === 1 ? 0.5 : idx / (points.length - 1);
      const x = Math.round(padL + rx * innerW);
      const yA = Math.round(padT + innerH - (p.a / maxYA) * innerH);
      const yB = Math.round(padT + innerH - (p.b / maxYB) * innerH);
      return { ...p, x, yA, yB };
    });
  });

  function smoothPath(coords: Array<{ x: number; y: number }>): string {
    if (coords.length === 0) return '';
    if (coords.length === 1) return `M ${coords[0].x} ${coords[0].y}`;
    let d = `M ${coords[0].x} ${coords[0].y}`;
    for (let i = 0; i < coords.length - 1; i++) {
      const p0 = coords[i];
      const p1 = coords[i + 1];
      const cx = Number(((p0.x + p1.x) / 2).toFixed(1));
      d += ` C ${cx} ${p0.y}, ${cx} ${p1.y}, ${p1.x} ${p1.y}`;
    }
    return d;
  }

  const lineA = $derived(smoothPath(plotted.map((p) => ({ x: p.x, y: p.yA }))));
  const lineB = $derived(smoothPath(plotted.map((p) => ({ x: p.x, y: p.yB }))));
  const areaA = $derived(
    plotted.length > 1
      ? `${lineA} L ${plotted[plotted.length - 1].x} ${padT + innerH} L ${plotted[0].x} ${padT + innerH} Z`
      : ''
  );
  const areaB = $derived(
    plotted.length > 1
      ? `${lineB} L ${plotted[plotted.length - 1].x} ${padT + innerH} L ${plotted[0].x} ${padT + innerH} Z`
      : ''
  );

  const yTicks = $derived([0, 0.5, 1]);
  const labelStride = $derived(Math.max(1, Math.ceil(points.length / 6)));
  const active = $derived(activeIdx !== null ? plotted[activeIdx] : null);

  function shouldShowXLabel(idx: number): boolean {
    const last = plotted.length - 1;
    if (idx === 0 || idx === last) return true;
    const minGap = Math.max(2, Math.ceil(labelStride * 0.75));
    return idx % labelStride === 0 && last - idx >= minGap;
  }

  function handleChartKeydown(e: KeyboardEvent) {
    if (plotted.length === 0) return;
    const last = plotted.length - 1;
    if (e.key === 'ArrowRight') {
      e.preventDefault();
      activeIdx = activeIdx === null ? 0 : Math.min(last, activeIdx + 1);
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault();
      activeIdx = activeIdx === null ? last : Math.max(0, activeIdx - 1);
    } else if (e.key === 'Home') {
      e.preventDefault();
      activeIdx = 0;
    } else if (e.key === 'End') {
      e.preventDefault();
      activeIdx = last;
    } else if (e.key === 'Escape') {
      activeIdx = null;
    }
  }
</script>

<div class="hydro-card flex h-full flex-col rounded-2xl border border-border/80 bg-card">
  <div class="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border/70 px-4">
    <h3 class="truncate text-xs font-semibold text-foreground">{title}</h3>
    <div class="flex items-center gap-2 shrink-0">
      {#if points.length > 0}
        <div class="inline-flex items-center rounded-full border border-border/80 bg-muted/50 p-0.5 text-[11px]">
          <button
            type="button"
            aria-pressed={viewMode === 'chart'}
            onclick={() => { viewMode = 'chart'; }}
            class="rounded-full px-2.5 py-0.5 font-medium transition-all cursor-pointer {viewMode === 'chart'
              ? 'bg-card text-foreground shadow-2xs'
              : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('dashboard.chart.viewChart')}
          </button>
          <button
            type="button"
            aria-pressed={viewMode === 'table'}
            onclick={() => { viewMode = 'table'; }}
            class="rounded-full px-2.5 py-0.5 font-medium transition-all cursor-pointer {viewMode === 'table'
              ? 'bg-card text-foreground shadow-2xs'
              : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('dashboard.chart.viewTable')}
          </button>
        </div>
      {/if}
      {#if rangeOptions.length > 0 && onRangeChange}
        <div class="hidden sm:inline-flex items-center rounded-full border border-border/80 bg-muted/50 p-0.5 text-[11px]">
          {#each rangeOptions as opt (opt.id)}
            <button
              type="button"
              onclick={() => onRangeChange?.(opt.id)}
              class="rounded-full px-2 py-0.5 font-medium transition-all cursor-pointer {selectedRange === opt.id
                ? 'bg-card text-foreground shadow-2xs'
                : 'text-muted-foreground hover:text-foreground'}"
            >
              {opt.label}
            </button>
          {/each}
        </div>
      {/if}
      {#if actionLabel && actionHref}
        <button
          type="button"
          onclick={() => router.navigate(actionHref!)}
          class="hidden sm:inline text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
        >
          {actionLabel} →
        </button>
      {/if}
    </div>
  </div>

  <div class="flex flex-1 flex-col justify-between p-4">
    <div class="mb-3 flex min-h-6 items-center justify-between gap-3">
      <div class="flex items-center gap-4 text-xs text-muted-foreground">
        <span class="inline-flex items-center gap-1.5">
          <span class="size-2 rounded-full bg-blue-500"></span>
          <span>{seriesALabel}</span>
        </span>
        <span class="inline-flex items-center gap-1.5">
          <span class="size-2 rounded-full bg-orange-500"></span>
          <span>{seriesBLabel}</span>
        </span>
      </div>
      {#if active && viewMode === 'chart'}
        <div
          aria-live="polite"
          class="flex items-center gap-2.5 rounded-full bg-foreground px-3 py-1 text-[11px] font-medium text-background shadow-md tabular-nums"
        >
          <span>{active.label}</span>
          <span class="text-sky-300 dark:text-blue-600">{active.formattedA ?? formatTick(active.a)}</span>
          <span class="text-amber-300 dark:text-orange-600">{active.formattedB ?? formatTickB(active.b)}</span>
        </div>
      {/if}
    </div>

    {#if points.length === 0}
      <div class="flex flex-1 items-center justify-center py-8 text-xs text-muted-foreground">{emptyLabel ?? t('dashboard.studio.noItems')}</div>
    {:else if viewMode === 'table'}
      <div class="max-h-52 overflow-auto rounded-xl border border-border/80">
        <table class="w-full text-xs">
          <thead class="sticky top-0 bg-muted/80 text-muted-foreground backdrop-blur-xs">
            <tr>
              <th class="px-3 py-2 text-left font-medium">{t('dashboard.chart.colDate')}</th>
              <th class="px-3 py-2 text-right font-medium">{seriesALabel}</th>
              <th class="px-3 py-2 text-right font-medium">{seriesBLabel}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border/60">
            {#each points as pt, idx (`tbl-${pt.label}-${idx}`)}
              <tr class="hover:bg-muted/30">
                <td class="px-3 py-2 text-foreground">{pt.label}</td>
                <td class="px-3 py-2 text-right font-mono tabular-nums text-foreground">{pt.formattedA ?? formatTick(pt.a)}</td>
                <td class="px-3 py-2 text-right font-mono tabular-nums text-muted-foreground">{pt.formattedB ?? formatTickB(pt.b)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div
        role="application"
        tabindex="0"
        aria-label="{title} — {t('dashboard.chart.kbdHint')}"
        onkeydown={handleChartKeydown}
        onblur={() => { activeIdx = null; }}
        class="relative w-full rounded-lg focus:outline-none focus-visible:ring-1 focus-visible:ring-primary/35"
      >
        <svg viewBox="0 0 {W} {H}" class="h-48 w-full overflow-visible" role="img" aria-label={title}>
          <defs>
            <linearGradient id={gradAId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="#3b82f6" stop-opacity="0.22" />
              <stop offset="100%" stop-color="#3b82f6" stop-opacity="0" />
            </linearGradient>
            <linearGradient id={gradBId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stop-color="#f97316" stop-opacity="0.14" />
              <stop offset="100%" stop-color="#f97316" stop-opacity="0" />
            </linearGradient>
          </defs>

          {#each yTicks as ratio, i (i)}
            {@const ty = Math.round(padT + innerH - ratio * innerH)}
            <line
              x1={padL}
              y1={ty}
              x2={W - padR}
              y2={ty}
              stroke="currentColor"
              stroke-dasharray={i === 0 ? undefined : '3 3'}
              class={i === 0 ? 'text-border' : 'text-border/55'}
              stroke-width="1"
            />
            <text x={padL - 8} y={ty + 3} text-anchor="end" class="fill-muted-foreground text-[10px] tabular-nums">
              {formatTick(maxYA * ratio)}
            </text>
            {#if dualAxis}
              <text x={W - padR + 8} y={ty + 3} text-anchor="start" data-axis="right" class="fill-orange-500/85 text-[10px] tabular-nums">
                {formatTickB(maxYB * ratio)}
              </text>
            {/if}
          {/each}

          {#if active}
            <line
              x1={active.x}
              y1={padT}
              x2={active.x}
              y2={padT + innerH}
              stroke="currentColor"
              class="text-muted-foreground/45"
              stroke-dasharray="3 3"
              stroke-width="1"
            />
          {/if}

          {#if plotted.length > 1}
            <path d={areaB} fill="url(#{gradBId})" />
            <path d={areaA} fill="url(#{gradAId})" />
            <path d={lineB} fill="none" stroke="#f97316" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
            <path d={lineA} fill="none" stroke="#3b82f6" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
          {/if}

          {#each plotted as pt, idx (pt.label + '-' + idx)}
            {@const colW = Math.max(10, innerW / Math.max(1, plotted.length))}
            <g
              role="group"
              aria-label={pt.label}
              onmouseenter={() => { activeIdx = idx; }}
              onmouseleave={() => { activeIdx = null; }}
            >
              <rect x={pt.x - colW / 2} y={padT} width={colW} height={innerH} fill="transparent" class="cursor-crosshair" />
              {#if activeIdx === idx}
                <circle cx={pt.x} cy={pt.yB} r="5.5" fill="#f97316" opacity="0.22" />
                <circle cx={pt.x} cy={pt.yB} r="3.5" fill="#f97316" class="stroke-card" stroke-width="1.5" />
                <circle cx={pt.x} cy={pt.yA} r="5.5" fill="#3b82f6" opacity="0.22" />
                <circle cx={pt.x} cy={pt.yA} r="3.5" fill="#3b82f6" class="stroke-card" stroke-width="1.5" />
              {/if}
              {#if shouldShowXLabel(idx)}
                <text x={pt.x} y={H - 4} text-anchor="middle" data-x-label={pt.label} class="fill-muted-foreground text-[10px] tabular-nums">
                  {pt.label}
                </text>
              {/if}
            </g>
          {/each}
        </svg>
      </div>
    {/if}
  </div>
</div>
