<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { router } from '$lib/router.svelte';
  import type { ContentItem, Field } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import StatusPill from './StatusPill.svelte';
  import { formatExactDecimal } from '$lib/formatExactDecimal';
  import { isRelation, relationCell } from './relations';
  import { formatFieldCell } from './format';
  import {
    MAX_RATING,
    clampRating,
    copyTextQuietly,
    displayUrlLabel,
    formatCurrencyCell,
    formatPercentCell,
    isSafeExternalUrl,
  } from './semanticFormats';

  interface Props {
    item: ContentItem;
    field: Field;
    fieldKey: string;
    slugLookup: Record<string, Record<string, string>>;
  }

  let { item, field, fieldKey, slugLookup }: Props = $props();
  let copied = $state(false);

  function isVideoUrl(val: unknown): boolean {
    return typeof val === 'string' && /\.(mp4|webm|mov)(\?|$)/i.test(val.trim());
  }

  async function copyVal(val: unknown, e: MouseEvent) {
    e.stopPropagation();
    if (val === null || val === undefined || val === '') return;
    if (await copyTextQuietly(String(val))) {
      copied = true;
      setTimeout(() => { copied = false; }, 1200);
    }
  }
</script>

{#if field.kind === 'boolean'}
  <Badge variant={item[fieldKey] ? 'success' : 'outline'} size="sm">
    {item[fieldKey] ? t('common.yes') : t('common.no')}
  </Badge>
{:else if field.kind === 'select'}
  <StatusPill value={item[fieldKey]} options={field.options} />
{:else if field.kind === 'number' && field.format === 'rating'}
  {@const stars = clampRating(item[fieldKey])}
  {#if item[fieldKey] === null || item[fieldKey] === undefined || item[fieldKey] === ''}
    <span class="font-mono text-muted-foreground">—</span>
  {:else}
    <span class="inline-flex items-center gap-0.5 text-xs" aria-label={t('schema.format.starLabel', { count: stars })}>
      {#each Array.from({ length: MAX_RATING }, (_, i) => i + 1) as s (s)}
        <span class={s <= stars ? 'text-amber-500' : 'text-muted-foreground/30'}>★</span>
      {/each}
    </span>
  {/if}
{:else if field.kind === 'number' && field.format === 'currency'}
  <span class="block text-end font-mono font-medium tabular-nums text-foreground">
    {formatCurrencyCell(field, item, item[fieldKey])}
  </span>
{:else if field.kind === 'number' && field.format === 'percent'}
  <span class="block text-end font-mono font-medium tabular-nums text-foreground">
    {formatPercentCell(field, item[fieldKey])}
  </span>
{:else if field.kind === 'number'}
  <span class="block text-end font-mono font-medium tabular-nums text-foreground">
    {item[fieldKey] === null || item[fieldKey] === undefined || item[fieldKey] === ''
      ? '—'
      : formatExactDecimal(String(item[fieldKey]), {
          decimals: (field as Field & { decimals?: number }).decimals,
        })}
  </span>
{:else if field.kind === 'text' && field.format === 'email' && item[fieldKey]}
  <span class="inline-flex items-center gap-1.5 max-w-full min-w-0 group/sem">
    <a
      href={`mailto:${String(item[fieldKey])}`}
      class="truncate text-primary hover:underline"
      onclick={(e) => e.stopPropagation()}
    >{String(item[fieldKey])}</a>
    <button
      type="button"
      class="opacity-0 group-hover/sem:opacity-80 hover:!opacity-100 text-[10px] text-muted-foreground hover:text-foreground cursor-pointer shrink-0"
      title={t('common.copy')}
      onclick={(e) => copyVal(item[fieldKey], e)}
    >{copied ? '✓' : '⧉'}</button>
  </span>
{:else if field.kind === 'text' && field.format === 'phone' && item[fieldKey]}
  <span class="inline-flex items-center gap-1.5 max-w-full min-w-0 group/sem">
    <a
      href={`tel:${String(item[fieldKey])}`}
      class="truncate font-mono text-primary hover:underline"
      onclick={(e) => e.stopPropagation()}
    >{String(item[fieldKey])}</a>
    <button
      type="button"
      class="opacity-0 group-hover/sem:opacity-80 hover:!opacity-100 text-[10px] text-muted-foreground hover:text-foreground cursor-pointer shrink-0"
      title={t('common.copy')}
      onclick={(e) => copyVal(item[fieldKey], e)}
    >{copied ? '✓' : '⧉'}</button>
  </span>
{:else if field.kind === 'text' && field.format === 'url' && item[fieldKey]}
  {#if isSafeExternalUrl(item[fieldKey])}
    <a
      href={item[fieldKey]}
      target="_blank"
      rel="noopener noreferrer"
      class="inline-flex items-center gap-1 max-w-full truncate text-primary hover:underline"
      onclick={(e) => e.stopPropagation()}
    >
      <span class="truncate">{displayUrlLabel(item[fieldKey])}</span>
      <span class="text-[10px] shrink-0" aria-hidden="true">↗</span>
    </a>
  {:else}
    <span class="font-medium text-foreground">{String(item[fieldKey])}</span>
  {/if}
{:else if field.kind === 'media' || field.widget === 'media'}
  {#if isVideoUrl(item[fieldKey])}
    <span class="inline-flex items-center px-1.5 py-0.5 rounded border border-border bg-muted/50 font-mono text-[10px]">MP4</span>
  {:else if item[fieldKey]}
    <div class="size-8 rounded border border-border bg-muted overflow-hidden inline-flex items-center justify-center">
      <img
        src={String(item[fieldKey])}
        alt="thumb"
        class="size-full object-cover"
        onerror={(e) => { (e.currentTarget as HTMLElement).style.display = 'none'; }}
      />
    </div>
  {:else}
    <span class="font-mono text-muted-foreground">—</span>
  {/if}
{:else if isRelation(field)}
  <span class="font-medium text-foreground">
    {relationCell(
      item,
      field,
      (name) => schema.getCollection(name)?.title_field,
      (target, k) => slugLookup[target]?.[k]
    )}
  </span>
{:else if fieldKey === 'order_id' && item[fieldKey] && schema.modules.commerce}
  <span class="inline-flex items-center gap-2">
    <span class="font-mono">{String(item[fieldKey])}</span>
    <button
      type="button"
      class="text-[11px] font-medium text-primary hover:underline cursor-pointer"
      onclick={(e) => {
        e.stopPropagation();
        router.navigate(`/commerce?order=${encodeURIComponent(String(item[fieldKey]))}`);
      }}
    >{t('schema.openOrder')} →</button>
  </span>
{:else}
  <span class="font-medium text-foreground">
    {formatFieldCell(field.kind, field.widget, item[fieldKey])}
  </span>
{/if}
