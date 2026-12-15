<script lang="ts">
  import { untrack } from 'svelte';
  import { api } from '$lib/api/client';
  import type { ApiResponse, Collection, Field } from '$lib/api/types';
  import { auth } from '$lib/stores/auth.svelte';
  import { t } from '$lib/i18n/index.svelte';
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
  let lastFilterSig = '';
  const colSeq: Record<string, number> = {};

  function canCalcField(f: Field): boolean {
    if (f.private) return false;
    if (f.read_permission && !auth.hasPermission(f.read_permission)) return false;
    return true;
  }

  function metricOptionsFor(f: Field): { value: CalcMetric; label: string }[] {
    const opts: { value: CalcMetric; label: string }[] = [
      { value: '', label: t('schema.calc.none') },
      { value: 'count', label: t('schema.calc.count') },
    ];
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

  function onMetricChange(f: Field, metric: CalcMetric) {
    const key = fieldKey(f);
    selectedMetric = { ...selectedMetric, [key]: metric };
    void computeColumn(f, metric, filterParams);
  }
</script>

<tfoot
  class="border-t border-border bg-muted/30 text-xs text-muted-foreground"
  data-testid="table-calculate-footer"
>
  <tr>
    {#if bulkEnabled}
      <td class="px-4 py-2"></td>
    {/if}
    {#each listFields as field (fieldKey(field))}
      {@const key = fieldKey(field)}
      {@const currentMetric = selectedMetric[key] ?? ''}
      {@const res = results[key]}
      <td class="px-4 py-2 align-middle">
        {#if canCalcField(field)}
          <div class="flex items-center gap-2 min-w-0">
            <select
              aria-label={`${t('schema.calc.label')} ${field.label || key}`}
              value={currentMetric}
              onchange={(e) =>
                onMetricChange(field, (e.currentTarget as HTMLSelectElement).value as CalcMetric)
              }
              class="h-7 max-w-[7.5rem] rounded-md border border-input bg-background px-1.5 text-[11px] font-medium text-muted-foreground hover:text-foreground focus:outline-none focus:ring-1 focus:ring-ring cursor-pointer"
            >
              {#each metricOptionsFor(field) as opt (opt.value)}
                <option value={opt.value}>{opt.label}</option>
              {/each}
            </select>
            {#if currentMetric && res}
              <span
                class="font-mono text-xs font-semibold tabular-nums text-foreground whitespace-nowrap"
                data-testid={`calc-result-${key}`}
              >{res.loading ? '…' : res.value}</span>
            {/if}
          </div>
        {/if}
      </td>
    {/each}
    {#if hasStatus}
      <td class="px-4 py-2"></td>
    {/if}
    <td class="px-4 py-2"></td>
  </tr>
</tfoot>
