<script lang="ts">
  import type { SelectOption } from '$lib/api/types';
  import { humanizeOptionLabel } from './aggregateQuery';

  interface Props {
    value: unknown;
    options?: (SelectOption | string)[];
    size?: 'sm' | 'md';
  }

  let { value, options, size = 'sm' }: Props = $props();

  const raw = $derived(value === null || value === undefined ? '' : String(value).trim());
  const displayLabel = $derived(humanizeOptionLabel(raw, options));

  type Tone = 'emerald' | 'sky' | 'amber' | 'rose' | 'neutral';

  const tone = $derived.by<Tone>(() => {
    const key = raw.toLowerCase();
    if (['paid', 'approved', 'completed', 'done', 'active', 'published', 'confirmed', 'delivered'].includes(key)) {
      return 'emerald';
    }
    if (['sent', 'in_progress', 'processing', 'shipped', 'scheduled', 'open'].includes(key)) {
      return 'sky';
    }
    if (['pending', 'waiting', 'waiting_approval', 'review', 'partial', 'hold'].includes(key)) {
      return 'amber';
    }
    if (['cancelled', 'canceled', 'void', 'rejected', 'failed', 'overdue', 'refunded', 'archived'].includes(key)) {
      return 'rose';
    }
    return 'neutral';
  });

  const pillClasses: Record<Tone, string> = {
    emerald: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    sky: 'border-sky-500/25 bg-sky-500/10 text-sky-700 dark:text-sky-300',
    amber: 'border-amber-500/25 bg-amber-500/10 text-amber-700 dark:text-amber-300',
    rose: 'border-rose-500/25 bg-rose-500/10 text-rose-700 dark:text-rose-300',
    neutral: 'border-border bg-muted/70 text-muted-foreground',
  };

  const dotClasses: Record<Tone, string> = {
    emerald: 'bg-emerald-500',
    sky: 'bg-sky-500',
    amber: 'bg-amber-500',
    rose: 'bg-rose-500',
    neutral: 'bg-muted-foreground/60',
  };
</script>

{#if !raw}
  <span class="font-mono text-muted-foreground">—</span>
{:else}
  <span
    data-testid="status-pill"
    data-tone={tone}
    class="inline-flex items-center gap-1.5 rounded-full border font-medium whitespace-nowrap {size === 'md'
      ? 'px-2.5 py-0.5 text-xs'
      : 'px-2 py-0.5 text-[11px]'} {pillClasses[tone]}"
  >
    <span class="size-1.5 rounded-full shrink-0 {dotClasses[tone]}" aria-hidden="true"></span>
    <span>{displayLabel}</span>
  </span>
{/if}
