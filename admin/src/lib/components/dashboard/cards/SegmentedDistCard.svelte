<script lang="ts">
  import { router } from '$lib/router.svelte';

  export interface SegmentedBucketItem {
    label: string;
    value: number;
    formattedValue: string;
    color: string;
  }

  interface Props {
    title: string;
    totalFormatted: string;
    buckets: SegmentedBucketItem[];
    href?: string;
  }

  let { title, totalFormatted, buckets, href }: Props = $props();

  const totalSum = $derived(buckets.reduce((acc, b) => acc + Math.max(0, b.value), 0));
  const colsClass = $derived(
    buckets.length >= 5
      ? 'grid-cols-2 sm:grid-cols-5'
      : buckets.length === 4
        ? 'grid-cols-2 sm:grid-cols-4'
        : buckets.length === 3
          ? 'grid-cols-3'
          : 'grid-cols-2'
  );
</script>

<div class="hydro-card flex h-full flex-col justify-between gap-3 rounded-2xl border border-border/80 bg-card px-5 py-4">
  <div class="flex items-center justify-between gap-3">
    {#if href}
      <button
        type="button"
        onclick={() => router.navigate(href!)}
        class="truncate text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
      >
        {title}
      </button>
    {:else}
      <span class="truncate text-xs font-medium text-muted-foreground">{title}</span>
    {/if}
    <span class="shrink-0 text-sm font-medium text-foreground tabular-nums">{totalFormatted}</span>
  </div>

  <div class="flex h-3 w-full overflow-hidden rounded-full bg-muted/40 gap-0.5">
    {#if totalSum > 0}
      {#each buckets as b (b.label)}
        {@const pct = (Math.max(0, b.value) / totalSum) * 100}
        {#if pct > 0}
          <div
            class="h-full first:rounded-l-full last:rounded-r-full transition-all duration-300"
            style="width: {pct}%; background-color: {b.color};"
            title="{b.label}: {b.formattedValue}"
          ></div>
        {/if}
      {/each}
    {/if}
  </div>

  <div class="grid {colsClass} gap-3">
    {#each buckets as b (b.label)}
      <div class="min-w-0">
        <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
          <span class="size-2 shrink-0 rounded-[2px]" style="background-color: {b.color};"></span>
          <span class="truncate">{b.label}</span>
        </div>
        <div class="mt-0.5 truncate text-xs font-medium text-foreground tabular-nums">
          {b.formattedValue}
        </div>
      </div>
    {/each}
  </div>
</div>
