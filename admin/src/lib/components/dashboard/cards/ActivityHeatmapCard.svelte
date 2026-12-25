<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { i18n, t } from '$lib/i18n/index.svelte';

  interface Props {
    title: string;
    timestamps: string[];
    actionLabel?: string;
    actionHref?: string;
    emptyLabel?: string;
  }

  let { title, timestamps, actionLabel, actionHref, emptyLabel }: Props = $props();

  let viewMode = $state<'chart' | 'table'>('chart');
  let activeCell = $state<{ day: number; slot: number } | null>(null);

  const slots = ['00–04', '04–08', '08–12', '12–16', '16–20', '20–24'];

  const dayLabels = $derived.by(() => {
    const loc = i18n.locale || 'en';
    const base = new Date(2026, 0, 5); // Monday
    return Array.from({ length: 7 }, (_, i) => {
      const d = new Date(base);
      d.setDate(base.getDate() + i);
      return d.toLocaleDateString(loc, { weekday: 'short' });
    });
  });

  const matrix = $derived.by(() => {
    const grid = Array.from({ length: 7 }, () => Array.from({ length: 6 }, () => 0));
    let total = 0;
    let max = 0;
    let peak = { day: 0, slot: 0, count: 0 };

    for (const raw of timestamps) {
      if (!raw) continue;
      const dt = new Date(raw);
      if (Number.isNaN(dt.getTime())) continue;
      const dayIdx = (dt.getDay() + 6) % 7; // Mon=0..Sun=6
      const slotIdx = Math.min(5, Math.floor(dt.getHours() / 4));
      grid[dayIdx][slotIdx]++;
      total++;
      if (grid[dayIdx][slotIdx] > max) {
        max = grid[dayIdx][slotIdx];
        peak = { day: dayIdx, slot: slotIdx, count: max };
      }
    }

    return { grid, total, max, peak };
  });

  function cellTone(count: number, max: number): string {
    if (count <= 0 || max <= 0) return 'bg-muted/40 border-border/50';
    const ratio = count / max;
    if (ratio >= 0.75) return 'bg-primary border-primary/80 text-primary-foreground';
    if (ratio >= 0.5) return 'bg-primary/70 border-primary/60';
    if (ratio >= 0.25) return 'bg-primary/45 border-primary/40';
    return 'bg-primary/20 border-primary/25';
  }

  function handleCellKeydown(e: KeyboardEvent, day: number, slot: number) {
    let nextDay = day;
    let nextSlot = slot;
    if (e.key === 'ArrowRight') nextSlot = Math.min(5, slot + 1);
    else if (e.key === 'ArrowLeft') nextSlot = Math.max(0, slot - 1);
    else if (e.key === 'ArrowDown') nextDay = Math.min(6, day + 1);
    else if (e.key === 'ArrowUp') nextDay = Math.max(0, day - 1);
    else return;
    e.preventDefault();
    const target = (e.currentTarget as HTMLElement)
      .closest('[data-heatmap-grid]')
      ?.querySelector<HTMLButtonElement>(`[data-cell="${nextDay}-${nextSlot}"]`);
    target?.focus();
  }
</script>

<div class="flex h-full flex-col rounded-lg border border-border bg-card">
  <div class="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border px-3 sm:px-4">
    <h3 class="truncate text-xs font-medium text-foreground">{title}</h3>
    <div class="flex items-center gap-2 shrink-0">
      {#if matrix.total > 0}
        <div class="inline-flex items-center rounded-md border border-border bg-muted/40 p-0.5 text-[11px]">
          <button
            type="button"
            aria-pressed={viewMode === 'chart'}
            onclick={() => { viewMode = 'chart'; }}
            class="rounded-[4px] px-1.5 py-0.5 font-medium transition-colors cursor-pointer {viewMode === 'chart'
              ? 'bg-background text-foreground shadow-2xs'
              : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('dashboard.chart.viewChart')}
          </button>
          <button
            type="button"
            aria-pressed={viewMode === 'table'}
            onclick={() => { viewMode = 'table'; }}
            class="rounded-[4px] px-1.5 py-0.5 font-medium transition-colors cursor-pointer {viewMode === 'table'
              ? 'bg-background text-foreground shadow-2xs'
              : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('dashboard.chart.viewTable')}
          </button>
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

  <div class="flex flex-1 flex-col justify-between gap-2.5 p-3 sm:p-4">
    {#if matrix.total === 0}
      <div class="flex flex-1 items-center justify-center py-8 text-xs text-muted-foreground">
        {emptyLabel ?? t('dashboard.studio.noItems')}
      </div>
    {:else if viewMode === 'table'}
      <div class="max-h-52 overflow-auto rounded-md border border-border">
        <table class="w-full text-[11px]">
          <thead class="sticky top-0 bg-muted/80 text-muted-foreground backdrop-blur-xs">
            <tr>
              <th class="px-2 py-1 text-left font-medium">{t('dashboard.chart.colDay')}</th>
              {#each slots as slot (slot)}
                <th class="px-1.5 py-1 text-right font-mono font-medium">{slot}</th>
              {/each}
            </tr>
          </thead>
          <tbody class="divide-y divide-border/70">
            {#each dayLabels as day, dIdx (day)}
              <tr class="hover:bg-muted/30">
                <td class="px-2 py-1 font-medium text-foreground">{day}</td>
                {#each matrix.grid[dIdx] as count, sIdx (`${dIdx}-${sIdx}`)}
                  <td class="px-1.5 py-1 text-right font-mono tabular-nums text-muted-foreground">{count}</td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <div class="overflow-x-auto" data-heatmap-grid>
        <div class="min-w-[260px] space-y-1">
          <div class="grid grid-cols-[2.75rem_repeat(6,1fr)] gap-1 text-[10px] font-mono text-muted-foreground">
            <span></span>
            {#each slots as slot (slot)}
              <span class="text-center">{slot.slice(0, 2)}</span>
            {/each}
          </div>
          {#each dayLabels as day, dIdx (day)}
            <div class="grid grid-cols-[2.75rem_repeat(6,1fr)] items-center gap-1">
              <span class="truncate text-[10px] font-medium text-muted-foreground">{day}</span>
              {#each matrix.grid[dIdx] as count, sIdx (`${dIdx}-${sIdx}`)}
                <button
                  type="button"
                  data-cell={`${dIdx}-${sIdx}`}
                  aria-label="{day} {slots[sIdx]}: {count}"
                  onmouseenter={() => { activeCell = { day: dIdx, slot: sIdx }; }}
                  onmouseleave={() => { activeCell = null; }}
                  onfocus={() => { activeCell = { day: dIdx, slot: sIdx }; }}
                  onblur={() => { activeCell = null; }}
                  onkeydown={(e) => handleCellKeydown(e, dIdx, sIdx)}
                  class="h-6 rounded-[4px] border transition-colors cursor-pointer focus:outline-none focus:ring-1 focus:ring-ring {cellTone(count, matrix.max)}"
                ></button>
              {/each}
            </div>
          {/each}
        </div>
      </div>
    {/if}

    {#if matrix.total > 0}
      <div class="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
        <span aria-live="polite" class="truncate tabular-nums">
          {#if activeCell}
            {dayLabels[activeCell.day]} · {slots[activeCell.slot]}: <strong class="text-foreground">{matrix.grid[activeCell.day][activeCell.slot]}</strong>
          {:else}
            {t('dashboard.studio.heatmapPeak', { day: dayLabels[matrix.peak.day], slot: slots[matrix.peak.slot], count: matrix.peak.count })}
          {/if}
        </span>
        <span class="hidden sm:inline-flex items-center gap-1 shrink-0 text-[10px]">
          <span>{t('dashboard.studio.heatmapLow')}</span>
          <span class="size-2.5 rounded-[2px] border border-border/50 bg-muted/40"></span>
          <span class="size-2.5 rounded-[2px] bg-primary/20"></span>
          <span class="size-2.5 rounded-[2px] bg-primary/45"></span>
          <span class="size-2.5 rounded-[2px] bg-primary/70"></span>
          <span class="size-2.5 rounded-[2px] bg-primary"></span>
          <span>{t('dashboard.studio.heatmapHigh')}</span>
        </span>
      </div>
    {/if}
  </div>
</div>
