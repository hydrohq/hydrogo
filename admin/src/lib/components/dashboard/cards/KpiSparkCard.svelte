<script lang="ts" module>
  let sparkGradSeq = 0;
</script>

<script lang="ts">
  import { router } from '$lib/router.svelte';

  interface Props {
    label: string;
    value: string;
    subtitle: string;
    subtitleTone?: 'muted' | 'danger' | 'amber' | 'success';
    sparkline?: number[];
    href?: string;
    editMode?: boolean;
  }

  let {
    label,
    value,
    subtitle,
    subtitleTone = 'muted',
    sparkline = [],
    href,
    editMode = false,
  }: Props = $props();

  const gradId = `kpi-spark-${++sparkGradSeq}`;

  const strokeColor = $derived(
    subtitleTone === 'danger'
      ? '#f43f5e'
      : subtitleTone === 'amber'
        ? '#f59e0b'
        : subtitleTone === 'success'
          ? '#10b981'
          : '#3b82f6'
  );

  const subPillClass = $derived(
    subtitleTone === 'danger'
      ? 'bg-rose-500/12 text-rose-600 dark:text-rose-400 border border-rose-500/20'
      : subtitleTone === 'amber'
        ? 'bg-amber-500/12 text-amber-700 dark:text-amber-400 border border-amber-500/20'
        : subtitleTone === 'success'
          ? 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-400 border border-emerald-500/20'
          : ''
  );

  function smoothCurve(pts: Array<{ x: number; y: number }>): string {
    if (pts.length === 0) return '';
    if (pts.length === 1) return `M ${pts[0].x} ${pts[0].y}`;
    let d = `M ${pts[0].x} ${pts[0].y}`;
    for (let i = 0; i < pts.length - 1; i++) {
      const p0 = pts[i];
      const p1 = pts[i + 1];
      const cx = Number(((p0.x + p1.x) / 2).toFixed(1));
      d += ` C ${cx} ${p0.y}, ${cx} ${p1.y}, ${p1.x} ${p1.y}`;
    }
    return d;
  }

  const spark = $derived.by(() => {
    if (!sparkline || sparkline.length < 2) return null;
    const min = Math.min(...sparkline);
    const max = Math.max(...sparkline);
    const span = max - min || 1;
    const w = 80;
    const h = 28;
    const padX = 4;
    const padY = 4;
    const pts = sparkline.map((v, i) => {
      const x = (i / (sparkline.length - 1)) * (w - padX * 2) + padX;
      const y = h - padY - ((v - min) / span) * (h - padY * 2);
      return { x: Number(x.toFixed(1)), y: Number(y.toFixed(1)) };
    });
    const line = smoothCurve(pts);
    const last = pts[pts.length - 1];
    const first = pts[0];
    const area = `${line} L ${last.x} ${h} L ${first.x} ${h} Z`;
    return { line, area, last };
  });

  function handleClick() {
    if (editMode || !href) return;
    router.navigate(href);
  }
</script>

{#snippet cardBody()}
  <div class="flex items-center justify-between gap-2">
    <span class="truncate text-xs font-medium text-muted-foreground">{label}</span>
    <span class="size-2 shrink-0 rounded-full opacity-85" style="background-color: {strokeColor};"></span>
  </div>
  <div class="flex items-end justify-between gap-3">
    <span class="truncate text-2xl font-semibold leading-none tracking-tight text-foreground tabular-nums xl:text-[28px]">{value}</span>
    {#if spark}
      <svg viewBox="0 0 80 28" class="h-7 w-16 shrink-0 overflow-visible xl:w-20" aria-hidden="true">
        <defs>
          <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color={strokeColor} stop-opacity="0.28" />
            <stop offset="100%" stop-color={strokeColor} stop-opacity="0" />
          </linearGradient>
        </defs>
        <path d={spark.area} fill="url(#{gradId})" />
        <path d={spark.line} fill="none" stroke={strokeColor} stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" />
        <circle cx={spark.last.x} cy={spark.last.y} r="4.5" fill={strokeColor} opacity="0.22" />
        <circle cx={spark.last.x} cy={spark.last.y} r="2.5" fill={strokeColor} class="stroke-card" stroke-width="1.4" />
      </svg>
    {/if}
  </div>
  {#if subPillClass}
    <span class="inline-flex w-fit max-w-full items-center rounded-full px-2.5 py-0.5 text-[11px] font-medium truncate {subPillClass}">{subtitle}</span>
  {:else}
    <span class="truncate text-xs text-muted-foreground">{subtitle}</span>
  {/if}
{/snippet}

{#if href && !editMode}
  <button
    type="button"
    onclick={handleClick}
    class="hydro-card group flex h-full w-full flex-col justify-between gap-3 rounded-2xl border border-border/80 bg-card p-5 text-left transition-all hover:border-foreground/20 cursor-pointer"
  >
    {@render cardBody()}
  </button>
{:else}
  <div class="hydro-card flex h-full w-full flex-col justify-between gap-3 rounded-2xl border border-border/80 bg-card p-5 text-left">
    {@render cardBody()}
  </div>
{/if}
