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

  interface Props {
    item: ContentItem;
    field: Field;
    fieldKey: string;
    slugLookup: Record<string, Record<string, string>>;
  }

  let { item, field, fieldKey, slugLookup }: Props = $props();

  function isVideoUrl(val: unknown): boolean {
    return typeof val === 'string' && /\.(mp4|webm|mov)(\?|$)/i.test(val.trim());
  }
</script>

{#if field.kind === 'boolean'}
  <Badge variant={item[fieldKey] ? 'success' : 'outline'} size="sm">
    {item[fieldKey] ? t('common.yes') : t('common.no')}
  </Badge>
{:else if field.kind === 'select'}
  <StatusPill value={item[fieldKey]} options={field.options} />
{:else if field.kind === 'number'}
  <span class="block text-right font-mono font-medium tabular-nums text-foreground">
    {item[fieldKey] === null || item[fieldKey] === undefined || item[fieldKey] === ''
      ? '—'
      : formatExactDecimal(String(item[fieldKey]), {
          decimals: (field as Field & { decimals?: number }).decimals,
        })}
  </span>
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
