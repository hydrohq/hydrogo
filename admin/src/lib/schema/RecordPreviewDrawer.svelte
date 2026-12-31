<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';
  import type { Collection, ContentItem, Field } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import StatusPill from './StatusPill.svelte';
  import { formatExactDecimal } from '$lib/formatExactDecimal';
  import { formatFieldCell } from './format';
  import { isRelation, recordTitle, relationCell } from './relations';
  import { schema } from '$lib/stores/schema.svelte';

  interface Props {
    open: boolean;
    collection: Collection;
    item: ContentItem | null;
    slugLookup: Record<string, Record<string, string>>;
    onclose: () => void;
    onOpenFull: (id: string) => void;
    onDelete?: (id: string) => void;
  }

  let { open, collection, item, slugLookup, onclose, onOpenFull, onDelete }: Props = $props();

  function fk(f: Field): string {
    return f.id || f.name || '';
  }

  const visibleFields = $derived(
    (collection.fields ?? []).filter((f) => !f.private && f.kind !== 'lines')
  );

  const title = $derived(item ? recordTitle(item, collection.title_field) : '');

  const stateField = $derived.by(() => {
    const sf = collection.state_machine?.field;
    if (!sf) return null;
    return (collection.fields ?? []).find((f) => fk(f) === sf) ?? null;
  });

  function handleWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') onclose();
  }
</script>

<svelte:window onkeydown={handleWindowKey} />

{#if open && item}
  <div use:portal class="fixed inset-0 z-[55] flex justify-end" data-testid="record-preview-drawer">
    <button
      type="button"
      aria-label={t('schema.drawer.close')}
      onclick={onclose}
      class="fixed inset-0 bg-black/45 backdrop-blur-[1px] border-0 cursor-default"
    ></button>

    <div
      role="dialog"
      aria-modal="true"
      aria-label={title || collection.label}
      class="relative z-10 w-full max-w-md h-full bg-card text-foreground border-l border-border shadow-2xl flex flex-col animate-in slide-in-from-right duration-150"
    >
      <div class="flex items-start justify-between gap-3 px-5 py-4 border-b border-border">
        <div class="min-w-0">
          <div class="flex items-center gap-2 flex-wrap">
            <h2 class="text-base font-semibold tracking-tight text-foreground truncate">{title}</h2>
            {#if stateField && item[fk(stateField)] !== undefined}
              <StatusPill value={item[fk(stateField)]} options={stateField.options} size="md" />
            {:else if item.status}
              <StatusPill value={item.status} />
            {/if}
          </div>
          <p class="mt-0.5 text-xs text-muted-foreground font-mono truncate">
            {collection.singular || collection.label} · {String(item.id)}
          </p>
        </div>

        <button
          type="button"
          aria-label={t('schema.drawer.close')}
          onclick={onclose}
          class="size-7 inline-flex items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer shrink-0"
        >
          <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M18 6 6 18M6 6l12 12"></path>
          </svg>
        </button>
      </div>

      <div class="flex-1 overflow-y-auto px-5 py-4 divide-y divide-border/60">
        {#each visibleFields as field (fk(field))}
          {@const key = fk(field)}
          {@const rawVal = item[key]}
          <div class="py-3 flex items-start justify-between gap-4 text-xs">
            <span class="text-muted-foreground font-medium shrink-0">{field.label || key}</span>
            <div class="text-right min-w-0 break-words">
              {#if field.kind === 'boolean'}
                <Badge variant={rawVal ? 'success' : 'outline'} size="sm">
                  {rawVal ? t('common.yes') : t('common.no')}
                </Badge>
              {:else if field.kind === 'select'}
                <StatusPill value={rawVal} options={field.options} />
              {:else if field.kind === 'number'}
                <span class="font-mono font-semibold tabular-nums text-foreground">
                  {rawVal === null || rawVal === undefined || rawVal === ''
                    ? '—'
                    : formatExactDecimal(String(rawVal), {
                        decimals: (field as Field & { decimals?: number }).decimals,
                      })}
                </span>
              {:else if isRelation(field)}
                <span class="font-medium text-foreground">
                  {relationCell(
                    item,
                    field,
                    (name) => schema.getCollection(name)?.title_field,
                    (target, k) => slugLookup[target]?.[k]
                  )}
                </span>
              {:else}
                <span class="text-foreground">
                  {formatFieldCell(field.kind, field.widget, rawVal)}
                </span>
              {/if}
            </div>
          </div>
        {/each}
      </div>

      <div class="px-5 py-3.5 border-t border-border bg-muted/20 flex items-center justify-between gap-2">
        {#if onDelete}
          <button
            type="button"
            onclick={() => onDelete(String(item.id))}
            class="h-8 px-3 rounded-md border border-destructive/30 bg-background hover:bg-destructive/10 text-xs font-medium text-destructive transition-colors cursor-pointer"
          >{t('common.delete')}</button>
        {:else}
          <span></span>
        {/if}
        <button
          type="button"
          data-testid="drawer-open-full"
          onclick={() => onOpenFull(String(item.id))}
          class="inline-flex items-center gap-1.5 h-8 px-3.5 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium shadow-xs cursor-pointer transition-colors"
        >
          <span>{t('schema.drawer.openFull')}</span>
          <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M5 12h14m-7-7 7 7-7 7"></path>
          </svg>
        </button>
      </div>
    </div>
  </div>
{/if}
