<script lang="ts">
  import { untrack } from 'svelte';
  import { api } from '$lib/api/client';
  import type { ApiResponse, Collection, Field } from '$lib/api/types';
  import { auth } from '$lib/stores/auth.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';
  import { formatExactDecimal } from '$lib/formatExactDecimal';
  import { fieldKey, type AggregatePayload, type CalcMetric } from './aggregateQuery';

  interface Props {
    collection: Collection;
    listFields: Field[];
    endpoint: string;
    bulkEnabled: boolean;
    hasStatus: boolean;
    filterParams: Record<string, string | number>;
    refreshKey?: number;
    selectedMetric?: Record<string, CalcMetric>;
  }

  let {
    collection,
    listFields,
    endpoint,
    bulkEnabled,
    hasStatus,
    filterParams,
    refreshKey = 0,
    selectedMetric = $bindable<Record<string, CalcMetric>>({}),
  }: Props = $props();

  let results = $state<Record<string, { loading: boolean; value: string }>>({});
  let openField = $state<string | null>(null);
  let menuPos = $state<{ left: number; top: number; alignRight: boolean }>({
    left: 0,
    top: 0,
    alignRight: false,
  });
  let lastFilterSig = '';
  const colSeq: Record<string, number> = {};

  function canCalcField(f: Field): boolean {
    if (f.private) return false;
    if (f.read_permission && !auth.hasPermission(f.read_permission)) return false;
    return true;
  }

  function metricOptionsFor(f: Field): { value: CalcMetric; label: string }[] {
    const opts: { value: CalcMetric; label: string }[] = [{ value: 'count', label: t('schema.calc.count') }];
    if (f.kind === 'number') {
      opts.push(
        { value: 'sum', label: t('schema.calc.sum') },
        { value: 'avg', label: t('schema.calc.avg') },
        { value: 'min', label: t('schema.calc.min') },
        { value: 'max', label: t('schema.calc.max') }
      );
    }
    return opts;
  }

  function shortMetricLabel(metric: CalcMetric): string {
    switch (metric) {
      case 'count':
        return t('schema.calc.count');
      case 'sum':
        return t('schema.calc.sum');
      case 'avg':
        return t('schema.calc.avg');
      case 'min':
        return t('schema.calc.min');
      case 'max':
        return t('schema.calc.max');
      default:
        return t('schema.calc.label');
    }
  }

  function extractMetricValue(payload: AggregatePayload | undefined, metric: CalcMetric, f: Field): string {
    const total = payload?.total;
    if (!total) return '0';
    if (metric === 'count') return Number(total.count ?? 0).toLocaleString();
    const key = fieldKey(f);
    const dec = (f as Field & { decimals?: number }).decimals;
    const raw =
      metric === 'sum'
        ? total.sums?.[key]
        : metric === 'avg'
          ? total.avgs?.[key]
          : metric === 'min'
            ? total.mins?.[key]
            : total.maxs?.[key];
    if (raw === undefined) return '—';
    return formatExactDecimal(raw, { decimals: metric === 'avg' ? dec ?? 2 : dec });
  }

  async function computeColumn(f: Field, metric: CalcMetric, filters: Record<string, string | number>) {
    const key = fieldKey(f);
    if (!key) return;
    if (!metric) {
      const next = { ...results };
      delete next[key];
      results = next;
      return;
    }
    const seq = (colSeq[key] = (colSeq[key] ?? 0) + 1);
    results = { ...results, [key]: { loading: true, value: results[key]?.value ?? '…' } };
    const params: Record<string, string | number> = {
      ...filters,
      metrics: metric === 'count' ? 'count' : `${metric}:${key}`,
    };
    try {
      const res = await api.get<ApiResponse<AggregatePayload>>(`${endpoint}/aggregate`, { params });
      if (seq !== colSeq[key]) return;
      results = {
        ...results,
        [key]: { loading: false, value: extractMetricValue(res?.data, metric, f) },
      };
    } catch {
      if (seq !== colSeq[key]) return;
      results = { ...results, [key]: { loading: false, value: '—' } };
    }
  }

  $effect(() => {
    const sig = `${collection.id}|${endpoint}|${refreshKey}|${JSON.stringify(filterParams)}`;
    if (sig === lastFilterSig) return;
    lastFilterSig = sig;
    const filters = filterParams;
    untrack(() => {
      for (const f of listFields) {
        const key = fieldKey(f);
        const active = selectedMetric[key];
        if (active) void computeColumn(f, active, filters);
      }
    });
  });

  function openMenuFor(field: Field, btn: HTMLButtonElement) {
    const key = fieldKey(field);
    if (openField === key) {
      openField = null;
      return;
    }
    const rect = btn.getBoundingClientRect();
    const alignRight = field.kind === 'number';
    menuPos = {
      left: alignRight ? rect.right : rect.left,
      top: Math.max(80, rect.top - 6),
      alignRight,
    };
    openField = key;
  }

  function pickMetric(f: Field, metric: CalcMetric) {
    const key = fieldKey(f);
    openField = null;
    selectedMetric = { ...selectedMetric, [key]: metric };
    void computeColumn(f, metric, filterParams);
  }

  function handleWindowClick(e: MouseEvent) {
    if (!openField) return;
    const el = e.target as HTMLElement | null;
    if (el?.closest('[data-calc-root]') || el?.closest('[data-calc-popover]')) return;
    openField = null;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (openField && e.key === 'Escape') openField = null;
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} />

<tfoot
  class="border-t border-border bg-background text-xs text-muted-foreground"
  data-testid="table-calculate-footer"
>
  <tr>
    {#if bulkEnabled}
      <td class="px-4 py-2 border-r border-border/50"></td>
    {/if}
    {#each listFields as field (fieldKey(field))}
      {@const key = fieldKey(field)}
      {@const currentMetric = selectedMetric[key] ?? ''}
      {@const res = results[key]}
      {@const isNum = field.kind === 'number'}
      <td class="px-3.5 py-2 align-middle border-r border-border/50 last:border-r-0 {isNum ? 'text-right' : ''}">
        {#if canCalcField(field)}
          <div class="inline-flex items-center gap-1.5" data-calc-root>
            <button
              type="button"
              aria-label={`${t('schema.calc.label')} ${field.label || key}`}
              aria-haspopup="menu"
              aria-expanded={openField === key}
              onclick={(e) => openMenuFor(field, e.currentTarget as HTMLButtonElement)}
              class="inline-flex items-center gap-1.5 h-7 px-2 rounded-md text-xs transition-colors cursor-pointer {currentMetric
                ? 'bg-accent/70 hover:bg-accent text-foreground border border-border/80'
                : 'text-muted-foreground hover:text-foreground hover:bg-accent/60 border border-transparent'}"
            >
              <span class={currentMetric ? 'text-muted-foreground font-medium text-[11px]' : 'font-medium text-[11px]'}>
                {shortMetricLabel(currentMetric)}
              </span>
              {#if currentMetric && res}
                <span
                  class="font-mono font-semibold tabular-nums text-foreground whitespace-nowrap"
                  data-testid={`calc-result-${key}`}
                >{res.loading ? '…' : res.value}</span>
              {/if}
              <svg class="size-3 opacity-60 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path d="m18 15-6-6-6 6"></path>
              </svg>
            </button>
          </div>
        {/if}
      </td>
    {/each}
    {#if hasStatus}
      <td class="px-3.5 py-2 border-r border-border/50"></td>
    {/if}
    <td class="px-4 py-2"></td>
  </tr>
</tfoot>

{#if openField}
  {@const activeField = listFields.find((f) => fieldKey(f) === openField)}
  {#if activeField}
    {@const activeMetric = selectedMetric[openField] ?? ''}
    <div
      use:portal
      role="menu"
      data-calc-popover
      aria-label={`${t('schema.calc.label')} ${activeField.label || openField}`}
      style={`position: fixed; top: ${menuPos.top}px; left: ${menuPos.left}px; transform: translate(${menuPos.alignRight ? '-100%' : '0'}, -100%);`}
      class="z-50 min-w-[9.5rem] rounded-xl border border-border bg-popover text-popover-foreground shadow-xl p-1 space-y-0.5"
    >
      {#each metricOptionsFor(activeField) as opt (opt.value)}
        <button
          type="button"
          role="menuitemradio"
          aria-checked={activeMetric === opt.value}
          onclick={() => pickMetric(activeField, opt.value)}
          class="w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors cursor-pointer {activeMetric === opt.value
            ? 'font-semibold text-foreground bg-accent/60'
            : 'text-foreground'}"
        >
          <span>{opt.label}</span>
          {#if activeMetric === opt.value}
            <svg class="size-3.5 text-primary shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
              <polyline points="20 6 9 17 4 12"></polyline>
            </svg>
          {/if}
        </button>
      {/each}
      {#if activeMetric}
        <div class="border-t border-border/60 my-0.5 pt-0.5">
          <button
            type="button"
            role="menuitem"
            onclick={() => pickMetric(activeField, '')}
            class="w-full flex items-center px-2.5 py-1.5 rounded-lg text-xs text-left text-muted-foreground hover:text-foreground hover:bg-accent transition-colors cursor-pointer"
          >{t('schema.calc.clear')}</button>
        </div>
      {/if}
    </div>
  {/if}
{/if}
