<script lang="ts">
  import type { Field } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import { humanizeOptionLabel } from './aggregateQuery';
  import {
    fieldKeyOf,
    filterOpLabel,
    formatFilterRuleChip,
    operatorsForField,
    type FilterOp,
    type FilterRule,
  } from './filterRules';

  interface Props {
    fields: Field[];
    rules: FilterRule[];
    mode?: 'trigger' | 'chips' | 'both';
    align?: 'left' | 'right';
    onchange: (nextRules: FilterRule[]) => void;
  }

  let { fields, rules, mode = 'both', align = 'right', onchange }: Props = $props();

  let open = $state(false);
  let containerEl = $state<HTMLDivElement | null>(null);
  let draftField = $state('');
  let draftOp = $state<FilterOp>('eq');
  let draftValue = $state('');

  const selectedField = $derived(
    fields.find((f) => fieldKeyOf(f) === draftField) ?? fields[0]
  );
  const availableOps = $derived(operatorsForField(selectedField));

  function syncDraftDefaults(targetField?: Field) {
    const f = targetField ?? fields[0];
    if (!f) return;
    draftField = fieldKeyOf(f);
    const ops = operatorsForField(f);
    if (!ops.includes(draftOp)) {
      draftOp = ops[0] ?? 'eq';
    }
    if (draftOp === 'null') {
      draftValue = 'true';
    } else if (f.kind === 'boolean') {
      draftValue = 'true';
    } else if (f.kind === 'select' && (draftOp === 'eq' || draftOp === 'ne')) {
      const firstOpt = f.options?.[0];
      draftValue = firstOpt
        ? typeof firstOpt === 'string'
          ? firstOpt
          : String(firstOpt.value)
        : '';
    } else {
      draftValue = '';
    }
  }

  function toggleOpen() {
    open = !open;
    if (open) {
      const current = fields.find((f) => fieldKeyOf(f) === draftField) ?? fields[0];
      syncDraftDefaults(current);
    }
  }

  function handleWindowClick(e: MouseEvent) {
    if (!open || !containerEl) return;
    if (!containerEl.contains(e.target as Node)) open = false;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') open = false;
  }

  function handleFieldChange(nextFieldId: string) {
    const f = fields.find((item) => fieldKeyOf(item) === nextFieldId);
    draftOp = operatorsForField(f)[0] ?? 'eq';
    syncDraftDefaults(f);
  }

  function handleOpChange(nextOp: FilterOp) {
    draftOp = nextOp;
    if (nextOp === 'null') {
      draftValue = 'true';
    } else if (selectedField?.kind === 'boolean') {
      draftValue = 'true';
    } else if (selectedField?.kind === 'select' && (nextOp === 'eq' || nextOp === 'ne')) {
      const firstOpt = selectedField.options?.[0];
      draftValue = firstOpt
        ? typeof firstOpt === 'string'
          ? firstOpt
          : String(firstOpt.value)
        : '';
    } else if (draftValue === 'true' || draftValue === 'false') {
      draftValue = '';
    }
  }

  function addRule(e?: Event) {
    if (e) e.preventDefault();
    const fk = selectedField ? fieldKeyOf(selectedField) : '';
    const trimmed = String(draftValue ?? '').trim();
    if (!fk || trimmed === '') return;
    const filtered = rules.filter((r) => !(r.field === fk && r.op === draftOp));
    onchange([...filtered, { field: fk, op: draftOp, value: trimmed }]);
    open = false;
  }

  function removeRule(index: number) {
    onchange(rules.filter((_, i) => i !== index));
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} />

{#if fields.length > 0}
  <div class="flex flex-wrap items-center gap-1.5" bind:this={containerEl}>
    {#if mode === 'trigger' || mode === 'both'}
    <div class="relative inline-flex items-center">
      <button
        type="button"
        data-testid="compound-filter-trigger"
        aria-haspopup="dialog"
        aria-expanded={open}
        onclick={toggleOpen}
        class="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md border text-xs font-medium transition-colors cursor-pointer {rules.length > 0
          ? 'border-primary/40 bg-primary/10 text-foreground'
          : 'border-border/70 sm:border-transparent hover:border-border bg-transparent hover:bg-muted/70 text-muted-foreground hover:text-foreground'}"
      >
        <svg class="size-3.5 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <polygon points="22 3 2 3 10 12.46 10 19 14 21 14 12.46 22 3"></polygon>
        </svg>
        <span>{t('schema.filters.add')}</span>
        {#if rules.length > 0}
          <span class="inline-flex items-center justify-center rounded-full bg-primary/20 text-foreground px-1.5 min-w-4 h-4 text-[10px] font-mono tabular-nums">
            {rules.length}
          </span>
        {/if}
      </button>

      {#if open}
        <div
          role="dialog"
          aria-label={t('schema.filters.add')}
          class="absolute {align === 'left' ? 'left-0' : 'left-0 sm:left-auto sm:right-0'} top-full mt-1.5 z-40 w-[min(20rem,calc(100vw-2rem))] rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-3"
        >
        <form onsubmit={addRule} class="space-y-2.5">
          <div class="space-y-1">
            <label for="hg-filter-field" class="block text-[11px] font-medium text-muted-foreground">
              {t('schema.filters.field')}
            </label>
            <select
              id="hg-filter-field"
              value={selectedField ? fieldKeyOf(selectedField) : ''}
              onchange={(e) => handleFieldChange((e.currentTarget as HTMLSelectElement).value)}
              class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            >
              {#each fields as f (fieldKeyOf(f))}
                <option value={fieldKeyOf(f)}>{f.label || fieldKeyOf(f)}</option>
              {/each}
            </select>
          </div>

          <div class="space-y-1">
            <label for="hg-filter-op" class="block text-[11px] font-medium text-muted-foreground">
              {t('schema.filters.operator')}
            </label>
            <select
              id="hg-filter-op"
              value={draftOp}
              onchange={(e) => handleOpChange((e.currentTarget as HTMLSelectElement).value as FilterOp)}
              class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            >
              {#each availableOps as op (op)}
                <option value={op}>{filterOpLabel(op)}</option>
              {/each}
            </select>
          </div>

          <div class="space-y-1">
            <label for="hg-filter-value" class="block text-[11px] font-medium text-muted-foreground">
              {t('schema.filters.value')}
            </label>
            {#if draftOp === 'null'}
              <select
                id="hg-filter-value"
                bind:value={draftValue}
                class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              >
                <option value="true">{t('schema.filters.isEmpty')}</option>
                <option value="false">{t('schema.filters.isSet')}</option>
              </select>
            {:else if selectedField?.kind === 'boolean'}
              <select
                id="hg-filter-value"
                bind:value={draftValue}
                class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              >
                <option value="true">{t('common.yes')}</option>
                <option value="false">{t('common.no')}</option>
              </select>
            {:else if selectedField?.kind === 'select' && (draftOp === 'eq' || draftOp === 'ne')}
              <select
                id="hg-filter-value"
                bind:value={draftValue}
                class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              >
                {#each selectedField.options ?? [] as opt (typeof opt === 'string' ? opt : String(opt.value))}
                  {@const optVal = typeof opt === 'string' ? opt : String(opt.value)}
                  {@const optLabel = typeof opt === 'string' ? humanizeOptionLabel(opt) : opt.label}
                  <option value={optVal}>{optLabel}</option>
                {/each}
              </select>
            {:else if selectedField?.kind === 'number'}
              <input
                id="hg-filter-value"
                type="number"
                step="any"
                value={draftValue}
                oninput={(e) => { draftValue = (e.currentTarget as HTMLInputElement).value; }}
                placeholder={t('schema.filters.valuePlaceholder')}
                class="h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              />
            {:else if selectedField?.kind === 'date'}
              <input
                id="hg-filter-value"
                type="date"
                bind:value={draftValue}
                class="h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              />
            {:else}
              <input
                id="hg-filter-value"
                type="text"
                bind:value={draftValue}
                placeholder={draftOp === 'in'
                  ? t('schema.filters.inPlaceholder')
                  : t('schema.filters.valuePlaceholder')}
                class="h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              />
            {/if}
          </div>

          <div class="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onclick={() => { open = false; }}
              class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground cursor-pointer"
            >{t('common.cancel')}</button>
            <button
              type="submit"
              data-testid="compound-filter-apply"
              disabled={String(draftValue ?? '').trim() === ''}
              class="h-7 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium cursor-pointer disabled:opacity-50"
            >{t('schema.filters.apply')}</button>
          </div>
        </form>
        </div>
      {/if}
    </div>
    {/if}

    {#if mode === 'chips' || mode === 'both'}
    {#each rules as rule, idx (`${rule.field}-${rule.op}`)}
      {@const ruleField = fields.find((f) => fieldKeyOf(f) === rule.field)}
      <span
        data-filter-chip={`${rule.field}:${rule.op}`}
        class="inline-flex items-center gap-1 h-6 pl-2 pr-1 rounded-md border border-border bg-background text-xs font-medium text-foreground shadow-2xs"
      >
        <span class="truncate max-w-[14rem]">{formatFilterRuleChip(rule, ruleField)}</span>
        <button
          type="button"
          aria-label={t('schema.filter.clear')}
          onclick={() => removeRule(idx)}
          class="size-4 inline-flex items-center justify-center rounded text-muted-foreground hover:text-foreground hover:bg-muted cursor-pointer"
        >
          <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M18 6 6 18M6 6l12 12"></path>
          </svg>
        </button>
      </span>
    {/each}

    {#if rules.length > 1}
      <button
        type="button"
        onclick={() => onchange([])}
        class="h-6 px-2 rounded-md text-xs text-muted-foreground hover:text-foreground hover:bg-muted/70 transition-colors cursor-pointer"
      >{t('schema.filters.clearAll')}</button>
    {/if}
    {/if}
  </div>
{/if}
