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

  const spark = $derived.by(() => {
    if (!sparkline || sparkline.length < 2) return null;
    const min = Math.min(...sparkline);
    const max = Math.max(...sparkline);
    const span = max - min || 1;
    const w = 72;
    const h = 24;
    const pad = 3;
    const pts = sparkline.map((v, i) => {
      const x = (i / (sparkline.length - 1)) * (w - pad * 2) + pad;
      const y = h - pad - ((v - min) / span) * (h - pad * 2);
      return { x: Number(x.toFixed(1)), y: Number(y.toFixed(1)) };
    });
    const poly = pts.map((p) => `${p.x},${p.y}`).join(' ');
    const last = pts[pts.length - 1];
    return { poly, last };
  });

  const subToneClass = $derived(
    subtitleTone === 'danger'
      ? 'text-red-500 dark:text-red-400'
      : subtitleTone === 'amber'
        ? 'text-amber-600 dark:text-amber-400'
        : subtitleTone === 'success'
          ? 'text-emerald-600 dark:text-emerald-400'
          : 'text-muted-foreground'
  );

  function handleClick() {
    if (editMode || !href) return;
    router.navigate(href);
  }
</script>

{#if href && !editMode}
  <button
    type="button"
    onclick={handleClick}
    class="group flex h-full w-full flex-col justify-between gap-2 rounded-lg border border-border bg-card px-4 py-3 text-left transition-colors hover:border-muted-foreground/40 hover:bg-muted/20 cursor-pointer"
  >
    <span class="truncate text-xs font-medium text-muted-foreground">{label}</span>
    <div class="flex items-center justify-between gap-2">
      <span class="truncate text-xl font-normal tracking-tight text-foreground tabular-nums xl:text-2xl">{value}</span>
      {#if spark}
        <svg viewBox="0 0 72 24" class="h-5 w-14 shrink-0 overflow-visible xl:h-6 xl:w-[72px]" aria-hidden="true">
          <polyline
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
            stroke-linecap="round"
            stroke-linejoin="round"
            class="text-muted-foreground/70"
            points={spark.poly}
          />
          <circle
            cx={spark.last.x}
            cy={spark.last.y}
            r="2.5"
            fill="#3b82f6"
            class="stroke-card"
            stroke-width="1.25"
          />
        </svg>
      {/if}
    </div>
    <span class="truncate text-xs {subToneClass}">{subtitle}</span>
  </button>
{:else}
  <div class="flex h-full w-full flex-col justify-between gap-2 rounded-lg border border-border bg-card px-4 py-3 text-left">
    <span class="truncate text-xs font-medium text-muted-foreground">{label}</span>
    <div class="flex items-center justify-between gap-2">
      <span class="truncate text-xl font-normal tracking-tight text-foreground tabular-nums xl:text-2xl">{value}</span>
      {#if spark}
        <svg viewBox="0 0 72 24" class="h-5 w-14 shrink-0 overflow-visible xl:h-6 xl:w-[72px]" aria-hidden="true">
          <polyline
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
            stroke-linecap="round"
            stroke-linejoin="round"
            class="text-muted-foreground/70"
            points={spark.poly}
          />
          <circle
            cx={spark.last.x}
            cy={spark.last.y}
            r="2.5"
            fill="#3b82f6"
            class="stroke-card"
            stroke-width="1.25"
          />
        </svg>
      {/if}
    </div>
    <span class="truncate text-xs {subToneClass}">{subtitle}</span>
  </div>
{/if}
