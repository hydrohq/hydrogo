<script lang="ts">
  import { api } from '$lib/api/client';
  import type {
    AdminDashboardConfig,
    AdminDashboardWidget,
    ApiResponse,
  } from '$lib/api/types';
  import Button from '$lib/components/ui/Button.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import KpiCard from '$lib/components/charts/KpiCard.svelte';
  import BarChart, { type ChartSeriesRow } from '$lib/components/charts/BarChart.svelte';
  import LineChart from '$lib/components/charts/LineChart.svelte';
  import DonutChart from '$lib/components/charts/DonutChart.svelte';
  import SummaryTable from '$lib/components/charts/SummaryTable.svelte';
  import { i18n, t } from '$lib/i18n/index.svelte';

  interface Props {
    id: string;
  }

  interface AggregateGroupItem {
    key?: string | number | boolean;
    keys?: Record<string, string | number | boolean>;
    count: number;
    sums?: Record<string, string>;
    avgs?: Record<string, string>;
    mins?: Record<string, string>;
    maxs?: Record<string, string>;
  }

  interface AggregatePayload {
    total?: AggregateGroupItem;
    groups?: AggregateGroupItem[];
  }

  interface WidgetResult {
    loading: boolean;
    error: string;
    requestId: string;
    totalValue: string;
    totalCount: number;
    rows: ChartSeriesRow[];
  }

  let { id }: Props = $props();

  let dashboard = $state<AdminDashboardConfig | null>(null);
  let loading = $state(true);
  let errorMessage = $state('');
  let errorRequestId = $state('');

  let rangePreset = $state('30d');
  let customFrom = $state('');
  let customTo = $state('');
  let widgetResults = $state<Record<string, WidgetResult>>({});

  function metricValueFromGroup(group: AggregateGroupItem | undefined, widget: AdminDashboardWidget): string {
    if (!group) return '0';
    const metric = (widget.metric || 'count').toLowerCase();
    const field = widget.field || '';
    switch (metric) {
      case 'sum':
        return group.sums?.[field] ?? '0';
      case 'avg':
        return group.avgs?.[field] ?? '0';
      case 'min':
        return group.mins?.[field] ?? '0';
      case 'max':
        return group.maxs?.[field] ?? '0';
      default:
        return String(group.count ?? 0);
    }
  }

  function computeRangeBounds(): { from?: string; to?: string } {
    if (rangePreset === 'all') return {};
    if (rangePreset === 'custom') {
      return {
        from: customFrom.trim() || undefined,
        to: customTo.trim() || undefined,
      };
    }
    const days = rangePreset === '7d' ? 7 : rangePreset === '90d' ? 90 : rangePreset === '365d' ? 365 : 30;
    const end = new Date();
    const start = new Date(end.getTime() - days * 24 * 60 * 60 * 1000);
    return {
      from: start.toISOString().slice(0, 10),
      to: end.toISOString().slice(0, 10),
    };
  }

  function buildAggregateParams(dash: AdminDashboardConfig, widget: AdminDashboardWidget): URLSearchParams {
    const params = new URLSearchParams();
    const metric = (widget.metric || 'count').toLowerCase();
    if (metric === 'count' || !widget.field) {
      params.set('metrics', 'count');
    } else {
      params.set('metrics', `count,${metric}:${widget.field}`);
    }
    if (widget.group_by) {
      params.set('group_by', widget.group_by);
    }
    if (widget.date_trunc) {
      params.set('date_trunc', widget.date_trunc);
    }
    const bounds = computeRangeBounds();
    if (bounds.from) params.set('from', bounds.from);
    if (bounds.to) params.set('to', bounds.to);
    const dateField = widget.date_field || dash.date_field;
    if ((bounds.from || bounds.to) && dateField) {
      params.set('date_field', dateField);
    }
    if (widget.filters) {
      for (const [k, v] of Object.entries(widget.filters)) {
        params.set(`filter[${k}]`, v);
      }
    }
    return params;
  }

  async function runWidgetQuery(dash: AdminDashboardConfig, widget: AdminDashboardWidget) {
    widgetResults = {
      ...widgetResults,
      [widget.id]: {
        ...(widgetResults[widget.id] || { totalValue: '0', totalCount: 0, rows: [] }),
        loading: true,
        error: '',
        requestId: '',
      },
    };
    try {
      const qs = buildAggregateParams(dash, widget).toString();
      const res = await api.get<ApiResponse<AggregatePayload>>(
        `/api/v1/admin/content/${encodeURIComponent(widget.collection)}/aggregate?${qs}`,
      );
      const data = res?.data;
      const totalVal = metricValueFromGroup(data?.total, widget);
      const totalCnt = data?.total?.count ?? 0;
      const rawGroups = Array.isArray(data?.groups) ? data.groups : [];
      const sliced = widget.limit && widget.limit > 0 ? rawGroups.slice(0, widget.limit) : rawGroups;
      const rows: ChartSeriesRow[] = sliced.map((g) => ({
        label: g.key !== undefined && g.key !== null ? String(g.key) : g.keys ? Object.values(g.keys).join(' / ') : '',
        rawValue: metricValueFromGroup(g, widget),
        count: g.count,
      }));
      widgetResults = {
        ...widgetResults,
        [widget.id]: {
          loading: false,
          error: '',
          requestId: '',
          totalValue: totalVal,
          totalCount: totalCnt,
          rows,
        },
      };
    } catch (err: any) {
      widgetResults = {
        ...widgetResults,
        [widget.id]: {
          loading: false,
          error: err?.message || t('dashboards.widgetError'),
          requestId: err?.requestId || err?.request_id || '',
          totalValue: '0',
          totalCount: 0,
          rows: [],
        },
      };
    }
  }

  async function refreshWidgets(dash: AdminDashboardConfig) {
    await Promise.allSettled(dash.widgets.map((w) => runWidgetQuery(dash, w)));
  }

  async function loadDashboard(dashId: string) {
    loading = true;
    errorMessage = '';
    errorRequestId = '';
    widgetResults = {};
    try {
      const res = await api.get<ApiResponse<{ dashboard: AdminDashboardConfig }>>(
        `/api/v1/admin/dashboards/${encodeURIComponent(dashId)}`,
      );
      const loaded = res?.data?.dashboard ?? null;
      dashboard = loaded;
      if (loaded) {
        rangePreset = loaded.default_range || '30d';
        await refreshWidgets(loaded);
      }
    } catch (err: any) {
      dashboard = null;
      errorMessage = err?.message || t('dashboards.errorLoad');
      errorRequestId = err?.requestId || err?.request_id || '';
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const dashId = id;
    if (dashId) {
      void loadDashboard(dashId);
    }
  });

  function spanClass(span?: number): string {
    switch (span) {
      case 1:
        return 'col-span-1';
      case 3:
        return 'col-span-1 md:col-span-2 lg:col-span-3';
      case 4:
        return 'col-span-1 md:col-span-2 lg:col-span-4';
      default:
        return 'col-span-1 md:col-span-2';
    }
  }

  function exportCsv() {
    if (!dashboard) return;
    const lines = ['widget,group,count,value'];
    const esc = (v: string) => `"${v.replace(/"/g, '""')}"`;
    for (const w of dashboard.widgets) {
      const res = widgetResults[w.id];
      if (!res) continue;
      if (res.rows.length === 0) {
        lines.push([esc(w.title), esc('total'), String(res.totalCount), esc(res.totalValue)].join(','));
      } else {
        for (const row of res.rows) {
          lines.push([esc(w.title), esc(row.label), String(row.count ?? 0), esc(row.rawValue)].join(','));
        }
      }
    }
    const blob = new Blob([lines.join('\n')], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${dashboard.id}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  }
</script>

<div class="mx-auto flex w-full max-w-6xl flex-col gap-6 print:gap-4">
  {#if loading}
    <div class="flex min-h-[260px] items-center justify-center rounded-xl border border-border bg-card">
      <PageSpinner />
    </div>
  {:else if errorMessage}
    <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm text-destructive">
      <p class="font-medium">{errorMessage}</p>
      {#if errorRequestId}
        <p class="mt-0.5 text-xs opacity-80">{t('workflows.requestId', { id: errorRequestId })}</p>
      {/if}
    </div>
  {:else if dashboard}
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-2xl font-semibold tracking-tight">{dashboard.titles?.[i18n.locale] || dashboard.title}</h1>
        {#if dashboard.description}
          <p class="mt-1 text-sm text-muted-foreground">{dashboard.description}</p>
        {/if}
      </div>

      <div class="flex flex-wrap items-center gap-2 print:hidden">
        <select
          aria-label="Date range"
          bind:value={rangePreset}
          onchange={() => { if (rangePreset !== 'custom' && dashboard) void refreshWidgets(dashboard); }}
          class="h-9 rounded-md border border-border bg-card px-2.5 text-xs font-medium text-foreground"
        >
          <option value="7d">{t('dashboards.range.7d')}</option>
          <option value="30d">{t('dashboards.range.30d')}</option>
          <option value="90d">{t('dashboards.range.90d')}</option>
          <option value="365d">{t('dashboards.range.365d')}</option>
          <option value="all">{t('dashboards.range.all')}</option>
          <option value="custom">{t('dashboards.range.custom')}</option>
        </select>

        {#if rangePreset === 'custom'}
          <input
            type="date"
            aria-label={t('dashboards.from')}
            bind:value={customFrom}
            class="h-9 rounded-md border border-border bg-card px-2 text-xs text-foreground"
          />
          <input
            type="date"
            aria-label={t('dashboards.to')}
            bind:value={customTo}
            class="h-9 rounded-md border border-border bg-card px-2 text-xs text-foreground"
          />
          <Button variant="primary" size="sm" onclick={() => dashboard && void refreshWidgets(dashboard)}>
            {t('dashboards.apply')}
          </Button>
        {/if}

        <Button variant="outline" size="sm" onclick={exportCsv}>
          {t('dashboards.exportCsv')}
        </Button>
        <Button variant="outline" size="sm" onclick={() => window.print()}>
          {t('dashboards.print')}
        </Button>
        <Button variant="outline" size="sm" onclick={() => dashboard && void refreshWidgets(dashboard)}>
          {t('dashboards.refresh')}
        </Button>
      </div>
    </div>

    <div class="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-4">
      {#each dashboard.widgets as widget (widget.id)}
        {@const result = widgetResults[widget.id]}
        {@const fmtOpts = { format: widget.format, currency: widget.currency, decimals: widget.decimals }}
        <div class={spanClass(widget.span)} data-testid="dashboard-widget-{widget.id}">
          {#if !result || result.loading}
            <div class="flex min-h-[140px] items-center justify-center rounded-xl border border-border bg-card p-4">
              <PageSpinner />
            </div>
          {:else if result.error}
            <div class="rounded-xl border border-destructive/30 bg-destructive/10 p-4 text-xs text-destructive">
              <div class="font-semibold">{widget.title}</div>
              <div class="mt-1">{result.error}</div>
              {#if result.requestId}
                <div class="mt-0.5 opacity-80">{t('workflows.requestId', { id: result.requestId })}</div>
              {/if}
            </div>
          {:else if widget.type === 'kpi'}
            <KpiCard
              title={widget.title}
              value={result.totalValue}
              subtitle={`${result.totalCount} ${t('dashboards.count').toLowerCase()}`}
              format={fmtOpts}
            />
          {:else if widget.type === 'bar'}
            <BarChart
              title={widget.title}
              rows={result.rows}
              format={fmtOpts}
              emptyLabel={t('dashboards.emptyWidget')}
            />
          {:else if widget.type === 'line'}
            <LineChart
              title={widget.title}
              rows={result.rows}
              format={fmtOpts}
              emptyLabel={t('dashboards.emptyWidget')}
            />
          {:else if widget.type === 'donut'}
            <DonutChart
              title={widget.title}
              rows={result.rows}
              format={fmtOpts}
              emptyLabel={t('dashboards.emptyWidget')}
            />
          {:else}
            <SummaryTable
              title={widget.title}
              rows={result.rows}
              format={fmtOpts}
              groupLabel={t('dashboards.group')}
              valueLabel={t('dashboards.value')}
              countLabel={t('dashboards.count')}
              emptyLabel={t('dashboards.emptyWidget')}
            />
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</div>
