<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';

  type ReportKind = 'trial-balance' | 'ar' | 'ap';

  interface TrialBalanceRow {
    account_id: string;
    code: string;
    name: string;
    type: string;
    currency: string;
    debit_decimal: string;
    credit_decimal: string;
    net_debit_decimal: string;
    net_credit_decimal: string;
  }

  interface TrialBalanceReport {
    as_of: string;
    currency?: string;
    rows: TrialBalanceRow[];
    balanced: boolean;
    total_debit_decimal: string;
    total_credit_decimal: string;
    discrepancy_decimal: string;
  }

  interface AgingRow {
    account_id: string;
    code: string;
    name: string;
    entity_id?: string;
    currency: string;
    current_0_30_decimal: string;
    days_31_60_decimal: string;
    days_61_90_decimal: string;
    days_over_90_decimal: string;
    total_decimal: string;
  }

  interface AgingReport {
    kind: 'ar' | 'ap';
    as_of: string;
    currency?: string;
    rows: AgingRow[];
    total_0_30_decimal: string;
    total_31_60_decimal: string;
    total_61_90_decimal: string;
    total_over_90_decimal: string;
    grand_total_decimal: string;
  }

  let reportKind = $state<ReportKind>('trial-balance');
  let asOf = $state(new Date().toISOString().slice(0, 10));
  let currency = $state('');
  let loading = $state(false);
  let error = $state('');

  let trialBalance = $state<TrialBalanceReport | null>(null);
  let aging = $state<AgingReport | null>(null);

  const csvHref = $derived.by(() => {
    const params = new URLSearchParams({ format: 'csv', as_of: asOf });
    if (currency.trim()) params.set('currency', currency.trim().toUpperCase());
    if (reportKind === 'trial-balance') {
      return `/api/v1/admin/ledger/reports/trial-balance?${params.toString()}`;
    }
    params.set('kind', reportKind);
    return `/api/v1/admin/ledger/reports/aging?${params.toString()}`;
  });

  async function loadReport(kind = reportKind) {
    loading = true;
    error = '';
    try {
      const params: Record<string, string> = { as_of: asOf };
      if (currency.trim()) params.currency = currency.trim().toUpperCase();
      if (kind === 'trial-balance') {
        const res = await api.get<{ data: TrialBalanceReport }>('/api/v1/admin/ledger/reports/trial-balance', { params });
        trialBalance = res?.data ?? null;
        aging = null;
      } else {
        const res = await api.get<{ data: AgingReport }>('/api/v1/admin/ledger/reports/aging', {
          params: { ...params, kind },
        });
        aging = res?.data ?? null;
        trialBalance = null;
      }
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('ledger.errorLoad');
    } finally {
      loading = false;
    }
  }

  function selectKind(next: ReportKind) {
    reportKind = next;
    void loadReport(next);
  }

  $effect(() => {
    void loadReport(reportKind);
  });
</script>

<div class="space-y-4">
  <div class="flex flex-wrap items-end justify-between gap-3 print:hidden">
    <div class="inline-flex rounded-lg border border-border bg-background/60 p-0.5 text-xs">
      <button
        type="button"
        onclick={() => selectKind('trial-balance')}
        class="h-8 px-3 rounded-md font-medium cursor-pointer {reportKind === 'trial-balance' ? 'bg-card text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}"
      >{t('ledger.reports.trialBalance')}</button>
      <button
        type="button"
        onclick={() => selectKind('ar')}
        class="h-8 px-3 rounded-md font-medium cursor-pointer {reportKind === 'ar' ? 'bg-card text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}"
      >{t('ledger.reports.arAging')}</button>
      <button
        type="button"
        onclick={() => selectKind('ap')}
        class="h-8 px-3 rounded-md font-medium cursor-pointer {reportKind === 'ap' ? 'bg-card text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}"
      >{t('ledger.reports.apAging')}</button>
    </div>

    <div class="flex flex-wrap items-end gap-2">
      <div>
        <label for="report-as-of" class="block text-[11px] text-muted-foreground mb-1">{t('ledger.reports.asOf')}</label>
        <input id="report-as-of" type="date" bind:value={asOf} class="h-8 rounded-md border border-input bg-background px-2 text-xs" />
      </div>
      <div>
        <label for="report-currency" class="block text-[11px] text-muted-foreground mb-1">{t('ledger.currency')}</label>
        <input id="report-currency" type="text" bind:value={currency} maxlength="4" placeholder="TRY" class="h-8 w-20 rounded-md border border-input bg-background px-2 text-xs uppercase" />
      </div>
      <Button type="button" variant="outline" size="sm" onclick={() => loadReport()}>{t('ledger.applyFilter')}</Button>
      <a href={csvHref} class="inline-flex h-8 items-center rounded-md border border-input bg-background px-3 text-xs font-medium hover:bg-accent">{t('ledger.exportCsv')}</a>
      <Button type="button" variant="outline" size="sm" onclick={() => window.print()}>{t('ledger.print')}</Button>
    </div>
  </div>

  {#if error}
    <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm text-destructive">{error}</div>
  {/if}

  {#if loading}
    <PageSpinner />
  {:else if reportKind === 'trial-balance' && trialBalance}
    <div class="space-y-3">
      <div class="flex items-center justify-between gap-2">
        <div class="text-sm font-semibold">{t('ledger.reports.trialBalance')} · {trialBalance.as_of}</div>
        <Badge variant={trialBalance.balanced ? 'secondary' : 'destructive'} size="sm">
          {trialBalance.balanced ? t('ledger.reports.balanced') : `${t('ledger.reports.discrepancy')}: ${trialBalance.discrepancy_decimal}`}
        </Badge>
      </div>
      <div class="rounded-lg border border-border bg-card overflow-x-auto">
        <table class="w-full text-sm">
          <thead>
            <tr class="border-b border-border text-left text-xs uppercase tracking-wider text-muted-foreground">
              <th class="px-4 py-2.5 font-medium">{t('ledger.code')}</th>
              <th class="px-4 py-2.5 font-medium">{t('ledger.name')}</th>
              <th class="px-4 py-2.5 font-medium">{t('ledger.type')}</th>
              <th class="px-4 py-2.5 font-medium text-right">{t('ledger.debit')}</th>
              <th class="px-4 py-2.5 font-medium text-right">{t('ledger.credit')}</th>
            </tr>
          </thead>
          <tbody>
            {#each trialBalance.rows as row (row.account_id)}
              <tr class="border-b border-border/60">
                <td class="px-4 py-2.5 font-mono text-xs">{row.code}</td>
                <td class="px-4 py-2.5">{row.name}</td>
                <td class="px-4 py-2.5 text-xs text-muted-foreground">{row.type}</td>
                <td class="px-4 py-2.5 text-right tabular-nums">{row.debit_decimal}</td>
                <td class="px-4 py-2.5 text-right tabular-nums">{row.credit_decimal}</td>
              </tr>
            {/each}
          </tbody>
          <tfoot>
            <tr class="bg-muted/30 font-semibold">
              <td class="px-4 py-2.5" colspan="3">{t('ledger.reports.total')}</td>
              <td class="px-4 py-2.5 text-right tabular-nums">{trialBalance.total_debit_decimal}</td>
              <td class="px-4 py-2.5 text-right tabular-nums">{trialBalance.total_credit_decimal}</td>
            </tr>
          </tfoot>
        </table>
      </div>
    </div>
  {:else if aging}
    <div class="space-y-3">
      <div class="text-sm font-semibold">
        {aging.kind === 'ar' ? t('ledger.reports.arAging') : t('ledger.reports.apAging')} · {aging.as_of}
      </div>
      {#if aging.rows.length === 0}
        <div class="rounded-lg border border-border bg-card p-6 text-center text-sm text-muted-foreground">{t('ledger.reports.emptyAging')}</div>
      {:else}
        <div class="rounded-lg border border-border bg-card overflow-x-auto">
          <table class="w-full text-sm">
            <thead>
              <tr class="border-b border-border text-left text-xs uppercase tracking-wider text-muted-foreground">
                <th class="px-4 py-2.5 font-medium">{t('ledger.code')}</th>
                <th class="px-4 py-2.5 font-medium">{t('ledger.name')}</th>
                <th class="px-4 py-2.5 font-medium text-right">0–30d</th>
                <th class="px-4 py-2.5 font-medium text-right">31–60d</th>
                <th class="px-4 py-2.5 font-medium text-right">61–90d</th>
                <th class="px-4 py-2.5 font-medium text-right">90+d</th>
                <th class="px-4 py-2.5 font-medium text-right">{t('ledger.reports.total')}</th>
              </tr>
            </thead>
            <tbody>
              {#each aging.rows as row (row.account_id)}
                <tr class="border-b border-border/60">
                  <td class="px-4 py-2.5 font-mono text-xs">{row.code}</td>
                  <td class="px-4 py-2.5">{row.name}</td>
                  <td class="px-4 py-2.5 text-right tabular-nums">{row.current_0_30_decimal}</td>
                  <td class="px-4 py-2.5 text-right tabular-nums">{row.days_31_60_decimal}</td>
                  <td class="px-4 py-2.5 text-right tabular-nums">{row.days_61_90_decimal}</td>
                  <td class="px-4 py-2.5 text-right tabular-nums">{row.days_over_90_decimal}</td>
                  <td class="px-4 py-2.5 text-right font-medium tabular-nums">{row.total_decimal}</td>
                </tr>
              {/each}
            </tbody>
            <tfoot>
              <tr class="bg-muted/30 font-semibold">
                <td class="px-4 py-2.5" colspan="2">{t('ledger.reports.total')}</td>
                <td class="px-4 py-2.5 text-right tabular-nums">{aging.total_0_30_decimal}</td>
                <td class="px-4 py-2.5 text-right tabular-nums">{aging.total_31_60_decimal}</td>
                <td class="px-4 py-2.5 text-right tabular-nums">{aging.total_61_90_decimal}</td>
                <td class="px-4 py-2.5 text-right tabular-nums">{aging.total_over_90_decimal}</td>
                <td class="px-4 py-2.5 text-right tabular-nums">{aging.grand_total_decimal}</td>
              </tr>
            </tfoot>
          </table>
        </div>
      {/if}
    </div>
  {/if}
</div>
