<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import type {
    ApiResponse,
    LedgerAccountSummary,
    LedgerAccountType,
    LedgerDailyReconciliation,
    LedgerStatementPage,
  } from '$lib/api/types';
  import { auth } from '$lib/stores/auth.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import LedgerReportsTab from './LedgerReportsTab.svelte';
  import { t } from '$lib/i18n/index.svelte';

  type TabKind = 'accounts' | 'statement' | 'reconcile' | 'reports';

  let activeTab = $state<TabKind>('accounts');
  let loading = $state(true);
  let errorMessage = $state('');
  let errorRequestId = $state('');

  let accounts = $state<LedgerAccountSummary[]>([]);
  let selectedAccountId = $state('');

  let statement = $state<LedgerStatementPage | null>(null);
  let statementLoading = $state(false);
  let fromDate = $state('');
  let toDate = $state('');
  let stmtOffset = $state(0);
  const stmtLimit = 50;

  let reconcileDate = $state(new Date().toISOString().slice(0, 10));
  let reconciliation = $state<LedgerDailyReconciliation | null>(null);
  let reconcileLoading = $state(false);

  let createOpen = $state(false);
  let createCode = $state('');
  let createName = $state('');
  let createType = $state<LedgerAccountType>('asset');
  let createCurrency = $state('TRY');
  let createEntityType = $state('');
  let createEntityId = $state('');
  let createSubmitting = $state(false);
  let formError = $state('');

  let reverseOpen = $state(false);
  let reverseJournalId = $state('');
  let reverseReason = $state('');
  let reverseSubmitting = $state(false);
  let reverseError = $state('');

  const canManage = $derived(auth.hasPermission('admin.operations.manage'));

  function formatMinor(minor: number, currency: string): string {
    const neg = minor < 0 ? '-' : '';
    const abs = Math.abs(Math.trunc(minor));
    const major = Math.floor(abs / 100);
    const frac = String(abs % 100).padStart(2, '0');
    return `${neg}${major.toLocaleString('en-US')}.${frac} ${currency || ''}`.trim();
  }

  function formatTypeLabel(type: string): string {
    switch (type) {
      case 'asset':
        return t('ledger.type.asset');
      case 'liability':
        return t('ledger.type.liability');
      case 'equity':
        return t('ledger.type.equity');
      case 'revenue':
        return t('ledger.type.revenue');
      case 'expense':
        return t('ledger.type.expense');
      default:
        return type;
    }
  }

  function setError(err: any, key: 'ledger.errorLoad' | 'ledger.errorAction') {
    errorMessage = err?.message || t(key);
    errorRequestId = err?.requestId || err?.request_id || '';
  }

  async function loadAccounts() {
    loading = true;
    errorMessage = '';
    errorRequestId = '';
    try {
      const res = await api.get<ApiResponse<{ accounts: LedgerAccountSummary[] }>>(
        '/api/v1/admin/ledger/accounts',
      );
      accounts = Array.isArray(res?.data?.accounts) ? res.data.accounts : [];
      if (!selectedAccountId && accounts.length > 0) {
        selectedAccountId = accounts[0].id;
      }
    } catch (err: any) {
      setError(err, 'ledger.errorLoad');
    } finally {
      loading = false;
    }
  }

  async function loadStatement(accountId = selectedAccountId, offset = stmtOffset) {
    if (!accountId) return;
    statementLoading = true;
    errorMessage = '';
    errorRequestId = '';
    try {
      const params = new URLSearchParams({
        limit: String(stmtLimit),
        offset: String(offset),
      });
      if (fromDate) params.set('from', fromDate);
      if (toDate) params.set('to', toDate);
      const res = await api.get<ApiResponse<LedgerStatementPage>>(
        `/api/v1/admin/ledger/accounts/${encodeURIComponent(accountId)}/statement?${params.toString()}`,
      );
      statement = res?.data || null;
      stmtOffset = offset;
    } catch (err: any) {
      setError(err, 'ledger.errorLoad');
    } finally {
      statementLoading = false;
    }
  }

  async function loadReconciliation(accountId = selectedAccountId) {
    if (!accountId) return;
    reconcileLoading = true;
    errorMessage = '';
    errorRequestId = '';
    try {
      const params = new URLSearchParams({ account_id: accountId });
      if (reconcileDate) params.set('date', reconcileDate);
      const res = await api.get<ApiResponse<LedgerDailyReconciliation>>(
        `/api/v1/admin/ledger/reconcile?${params.toString()}`,
      );
      reconciliation = res?.data || null;
    } catch (err: any) {
      setError(err, 'ledger.errorLoad');
    } finally {
      reconcileLoading = false;
    }
  }

  async function switchTab(tab: TabKind) {
    activeTab = tab;
    if (tab === 'statement' && selectedAccountId) {
      await loadStatement(selectedAccountId, 0);
    } else if (tab === 'reconcile' && selectedAccountId) {
      await loadReconciliation(selectedAccountId);
    }
  }

  async function openAccountStatement(accountId: string) {
    selectedAccountId = accountId;
    activeTab = 'statement';
    await loadStatement(accountId, 0);
  }

  async function submitCreateAccount(e: Event) {
    e.preventDefault();
    formError = '';
    createSubmitting = true;
    try {
      const res = await api.post<ApiResponse<{ account: LedgerAccountSummary }>>(
        '/api/v1/admin/ledger/accounts',
        {
          code: createCode.trim(),
          name: createName.trim(),
          type: createType,
          currency: createCurrency.trim().toUpperCase(),
          entity_type: createEntityType.trim(),
          entity_id: createEntityId.trim(),
        },
      );
      createOpen = false;
      createCode = '';
      createName = '';
      createEntityType = '';
      createEntityId = '';
      await loadAccounts();
      if (res?.data?.account?.id) {
        selectedAccountId = res.data.account.id;
      }
    } catch (err: any) {
      formError = err?.message || t('ledger.errorAction');
    } finally {
      createSubmitting = false;
    }
  }

  function openReverseModal(journalId: string) {
    reverseJournalId = journalId;
    reverseReason = '';
    reverseError = '';
    reverseOpen = true;
  }

  async function submitReverse(e: Event) {
    e.preventDefault();
    const trimmed = reverseReason.trim();
    if (!trimmed) {
      reverseError = t('ledger.reverseReasonRequired');
      return;
    }
    reverseSubmitting = true;
    reverseError = '';
    try {
      await api.post(
        `/api/v1/admin/ledger/journals/${encodeURIComponent(reverseJournalId)}/reverse`,
        { reason: trimmed },
      );
      reverseOpen = false;
      await Promise.all([loadAccounts(), loadStatement(selectedAccountId, stmtOffset)]);
    } catch (err: any) {
      reverseError = err?.message || t('ledger.errorAction');
    } finally {
      reverseSubmitting = false;
    }
  }

  function csvExportHref(): string {
    if (!selectedAccountId) return '#';
    const params = new URLSearchParams({ format: 'csv' });
    if (fromDate) params.set('from', fromDate);
    if (toDate) params.set('to', toDate);
    return `/api/v1/admin/ledger/accounts/${encodeURIComponent(selectedAccountId)}/statement?${params.toString()}`;
  }

  onMount(() => {
    void loadAccounts();
  });
</script>

<div class="w-full space-y-5">
  <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 print:hidden">
    <div>
      <h1 class="text-xl font-semibold tracking-tight">{t('ledger.title')}</h1>
      <p class="text-sm text-muted-foreground mt-0.5">{t('ledger.subtitle')}</p>
    </div>
    {#if canManage}
      <Button variant="primary" size="sm" onclick={() => { formError = ''; createOpen = true; }}>
        {t('ledger.newAccount')}
      </Button>
    {/if}
  </div>

  <div class="flex max-w-full items-center gap-1 overflow-x-auto whitespace-nowrap border-b border-border print:hidden" role="tablist">
    <button
      type="button"
      role="tab"
      aria-selected={activeTab === 'accounts'}
      onclick={() => switchTab('accounts')}
      class="px-3 py-2 text-sm font-medium border-b-2 transition-colors {activeTab === 'accounts' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}"
    >
      {t('ledger.tab.accounts')}
    </button>
    <button
      type="button"
      role="tab"
      aria-selected={activeTab === 'statement'}
      onclick={() => switchTab('statement')}
      class="px-3 py-2 text-sm font-medium border-b-2 transition-colors {activeTab === 'statement' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}"
    >
      {t('ledger.tab.statement')}
    </button>
    <button
      type="button"
      role="tab"
      aria-selected={activeTab === 'reconcile'}
      onclick={() => switchTab('reconcile')}
      class="px-3 py-2 text-sm font-medium border-b-2 transition-colors {activeTab === 'reconcile' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}"
    >
      {t('ledger.tab.reconcile')}
    </button>
    <button
      type="button"
      role="tab"
      aria-selected={activeTab === 'reports'}
      onclick={() => switchTab('reports')}
      class="px-3 py-2 text-sm font-medium border-b-2 transition-colors {activeTab === 'reports' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground'}"
    >
      {t('ledger.tab.reports')}
    </button>
  </div>

  {#if errorMessage}
    <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm text-destructive">
      {errorMessage}
      {#if errorRequestId}
        <span class="ml-2 text-xs opacity-75">({errorRequestId})</span>
      {/if}
    </div>
  {/if}

  {#if activeTab === 'accounts'}
    {#if loading}
      <PageSpinner />
    {:else if accounts.length === 0}
      <div class="rounded-2xl border border-border/80 bg-card p-8 text-center text-sm text-muted-foreground hydro-card">
        {t('ledger.emptyAccounts')}
      </div>
    {:else}
      <div class="rounded-2xl border border-border/80 bg-card overflow-x-auto hydro-card">
        <table class="w-full text-sm">
          <thead>
            <tr class="border-b border-border text-left text-xs uppercase tracking-wider text-muted-foreground">
              <th class="px-4 py-3 font-medium">{t('ledger.code')}</th>
              <th class="px-4 py-3 font-medium">{t('ledger.name')}</th>
              <th class="px-4 py-3 font-medium">{t('ledger.type')}</th>
              <th class="px-4 py-3 font-medium text-right">{t('ledger.debit')}</th>
              <th class="px-4 py-3 font-medium text-right">{t('ledger.credit')}</th>
              <th class="px-4 py-3 font-medium text-right">{t('ledger.balance')}</th>
              <th class="px-4 py-3 text-right"></th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border">
            {#each accounts as acc (acc.id)}
              <tr class="hover:bg-muted/30 transition-colors">
                <td class="px-4 py-3 font-mono text-xs">{acc.code}</td>
                <td class="px-4 py-3 font-medium">{acc.name}</td>
                <td class="px-4 py-3">
                  <Badge variant="outline" size="sm">{formatTypeLabel(acc.type)}</Badge>
                </td>
                <td class="px-4 py-3 text-right tabular-nums">{formatMinor(acc.debit_total_minor, acc.currency)}</td>
                <td class="px-4 py-3 text-right tabular-nums">{formatMinor(acc.credit_total_minor, acc.currency)}</td>
                <td class="px-4 py-3 text-right font-semibold tabular-nums">{formatMinor(acc.balance_minor, acc.currency)}</td>
                <td class="px-4 py-3 text-right">
                  <Button variant="ghost" size="sm" onclick={() => openAccountStatement(acc.id)}>
                    {t('ledger.viewStatement')}
                  </Button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  {:else if activeTab === 'statement'}
    <div class="flex flex-wrap items-end gap-3 rounded-2xl border border-border/80 bg-card p-4 hydro-card print:hidden">
      <div class="min-w-56 flex-1">
        <label class="block text-xs font-medium text-muted-foreground mb-1" for="stmt-account">{t('ledger.selectAccount')}</label>
        <select
          id="stmt-account"
          class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm"
          bind:value={selectedAccountId}
          onchange={() => loadStatement(selectedAccountId, 0)}
        >
          {#each accounts as acc (acc.id)}
            <option value={acc.id}>{acc.code} - {acc.name} ({acc.currency})</option>
          {/each}
        </select>
      </div>
      <div>
        <label class="block text-xs font-medium text-muted-foreground mb-1" for="stmt-from">{t('ledger.fromDate')}</label>
        <input id="stmt-from" type="date" class="h-9 rounded-md border border-input bg-background px-2.5 text-sm" bind:value={fromDate} />
      </div>
      <div>
        <label class="block text-xs font-medium text-muted-foreground mb-1" for="stmt-to">{t('ledger.toDate')}</label>
        <input id="stmt-to" type="date" class="h-9 rounded-md border border-input bg-background px-2.5 text-sm" bind:value={toDate} />
      </div>
      <Button variant="secondary" size="sm" onclick={() => loadStatement(selectedAccountId, 0)}>
        {t('ledger.applyFilter')}
      </Button>
      <a
        href={csvExportHref()}
        class="inline-flex items-center justify-center h-8 px-3 rounded-md border border-border bg-background text-xs font-medium hover:bg-muted transition-colors"
      >
        {t('ledger.exportCsv')}
      </a>
      <Button variant="outline" size="sm" onclick={() => window.print()}>
        {t('ledger.print')}
      </Button>
    </div>

    {#if statementLoading}
      <PageSpinner />
    {:else if statement}
      <div class="rounded-2xl border border-border/80 bg-card px-4 py-3 flex flex-wrap items-center justify-between gap-2 text-sm hydro-card">
        <span class="font-medium">{statement.account.code} - {statement.account.name}</span>
        <span class="tabular-nums text-muted-foreground">
          {t('ledger.openingBalance')}:
          <strong class="text-foreground ml-1">{formatMinor(statement.opening_balance_minor, statement.account.currency)}</strong>
        </span>
      </div>

      {#if statement.entries.length === 0}
        <div class="rounded-2xl border border-border/80 bg-card p-8 text-center text-sm text-muted-foreground hydro-card">
          {t('ledger.emptyStatement')}
        </div>
      {:else}
        <div class="rounded-2xl border border-border/80 bg-card overflow-x-auto hydro-card">
          <table class="w-full text-sm">
            <thead>
              <tr class="border-b border-border text-left text-xs uppercase tracking-wider text-muted-foreground">
                <th class="px-4 py-3 font-medium">{t('ledger.date')}</th>
                <th class="px-4 py-3 font-medium">{t('ledger.memo')}</th>
                <th class="px-4 py-3 font-medium">{t('ledger.reference')}</th>
                <th class="px-4 py-3 font-medium text-right">{t('ledger.debit')}</th>
                <th class="px-4 py-3 font-medium text-right">{t('ledger.credit')}</th>
                <th class="px-4 py-3 font-medium text-right">{t('ledger.balance')}</th>
                <th class="px-4 py-3 font-medium print:hidden">{t('ledger.status')}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border">
              {#each statement.entries as entry (entry.line_id)}
                <tr>
                  <td class="px-4 py-3 whitespace-nowrap text-xs text-muted-foreground tabular-nums">
                    {entry.posted_at.slice(0, 10)}
                  </td>
                  <td class="px-4 py-3">{entry.journal_memo || entry.line_memo}</td>
                  <td class="px-4 py-3 text-xs font-mono text-muted-foreground">
                    {entry.reference_type ? `${entry.reference_type}:${entry.reference_id}` : '-'}
                  </td>
                  <td class="px-4 py-3 text-right tabular-nums">
                    {entry.debit_minor > 0 ? formatMinor(entry.debit_minor, statement.account.currency) : '-'}
                  </td>
                  <td class="px-4 py-3 text-right tabular-nums">
                    {entry.credit_minor > 0 ? formatMinor(entry.credit_minor, statement.account.currency) : '-'}
                  </td>
                  <td class="px-4 py-3 text-right font-medium tabular-nums">
                    {formatMinor(entry.balance_after_minor, statement.account.currency)}
                  </td>
                  <td class="px-4 py-3 print:hidden">
                    {#if entry.reversed_by}
                      <Badge variant="warning" size="sm">{t('ledger.reversed')}</Badge>
                    {:else if entry.reverses_id}
                      <Badge variant="info" size="sm">{t('ledger.reversalEntry')}</Badge>
                    {:else if canManage}
                      <Button variant="ghost" size="sm" onclick={() => openReverseModal(entry.journal_id)}>
                        {t('ledger.reverse')}
                      </Button>
                    {/if}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>

        <div class="flex items-center justify-between text-xs text-muted-foreground print:hidden">
          <span>{statement.offset + 1}-{statement.offset + statement.entries.length} / {statement.total_count}</span>
          <div class="flex items-center gap-2">
            <Button variant="outline" size="sm" disabled={statement.offset === 0} onclick={() => loadStatement(selectedAccountId, Math.max(0, statement!.offset - stmtLimit))}>
              {t('ledger.prevPage')}
            </Button>
            <Button variant="outline" size="sm" disabled={!statement.has_more} onclick={() => loadStatement(selectedAccountId, statement!.offset + stmtLimit)}>
              {t('ledger.nextPage')}
            </Button>
          </div>
        </div>
      {/if}
    {/if}
  {:else if activeTab === 'reconcile'}
    <div class="flex flex-wrap items-end gap-3 rounded-2xl border border-border/80 bg-card p-4 hydro-card print:hidden">
      <div class="min-w-56 flex-1">
        <label class="block text-xs font-medium text-muted-foreground mb-1" for="rec-account">{t('ledger.selectAccount')}</label>
        <select
          id="rec-account"
          class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm"
          bind:value={selectedAccountId}
          onchange={() => loadReconciliation(selectedAccountId)}
        >
          {#each accounts as acc (acc.id)}
            <option value={acc.id}>{acc.code} - {acc.name} ({acc.currency})</option>
          {/each}
        </select>
      </div>
      <div>
        <label class="block text-xs font-medium text-muted-foreground mb-1" for="rec-date">{t('ledger.date')}</label>
        <input id="rec-date" type="date" class="h-9 rounded-md border border-input bg-background px-2.5 text-sm" bind:value={reconcileDate} />
      </div>
      <Button variant="secondary" size="sm" onclick={() => loadReconciliation(selectedAccountId)}>
        {t('ledger.applyFilter')}
      </Button>
    </div>

    {#if reconcileLoading}
      <PageSpinner />
    {:else if reconciliation}
      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
        <div class="rounded-2xl border border-border/80 bg-card p-4 hydro-card">
          <div class="text-xs text-muted-foreground">{t('ledger.openingBalance')}</div>
          <div class="mt-1 text-base font-semibold tabular-nums">{formatMinor(reconciliation.opening_balance_minor, reconciliation.account.currency)}</div>
        </div>
        <div class="rounded-2xl border border-border/80 bg-card p-4 hydro-card">
          <div class="text-xs text-muted-foreground">{t('ledger.dayDebit')}</div>
          <div class="mt-1 text-base font-semibold tabular-nums">{formatMinor(reconciliation.day_debit_minor, reconciliation.account.currency)}</div>
        </div>
        <div class="rounded-2xl border border-border/80 bg-card p-4 hydro-card">
          <div class="text-xs text-muted-foreground">{t('ledger.dayCredit')}</div>
          <div class="mt-1 text-base font-semibold tabular-nums">{formatMinor(reconciliation.day_credit_minor, reconciliation.account.currency)}</div>
        </div>
        <div class="rounded-2xl border border-border/80 bg-card p-4 hydro-card">
          <div class="text-xs text-muted-foreground">{t('ledger.closingBalance')}</div>
          <div class="mt-1 text-base font-semibold tabular-nums">{formatMinor(reconciliation.closing_balance_minor, reconciliation.account.currency)}</div>
        </div>
        <div class="rounded-2xl border border-border/80 bg-card p-4 hydro-card">
          <div class="text-xs text-muted-foreground">{t('ledger.journalCount')}</div>
          <div class="mt-1 text-base font-semibold tabular-nums">{reconciliation.journal_count}</div>
        </div>
      </div>
    {/if}
  {:else if activeTab === 'reports'}
    <LedgerReportsTab />
  {/if}
</div>

<Modal bind:open={createOpen} title={t('ledger.createTitle')}>
  <form class="space-y-4" onsubmit={submitCreateAccount}>
    {#if formError}
      <div class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">{formError}</div>
    {/if}
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <div>
        <label class="block text-xs font-medium mb-1" for="new-code">{t('ledger.code')}</label>
        <input id="new-code" class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm" bind:value={createCode} required />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1" for="new-currency">{t('ledger.currency')}</label>
        <input id="new-currency" class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm uppercase" bind:value={createCurrency} maxlength="4" required />
      </div>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <div>
        <label class="block text-xs font-medium mb-1" for="new-name">{t('ledger.name')}</label>
        <input id="new-name" class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm" bind:value={createName} required />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1" for="new-type">{t('ledger.type')}</label>
        <select id="new-type" class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm" bind:value={createType}>
          <option value="asset">{t('ledger.type.asset')}</option>
          <option value="liability">{t('ledger.type.liability')}</option>
          <option value="equity">{t('ledger.type.equity')}</option>
          <option value="revenue">{t('ledger.type.revenue')}</option>
          <option value="expense">{t('ledger.type.expense')}</option>
        </select>
      </div>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <div>
        <label class="block text-xs font-medium mb-1" for="new-etype">{t('ledger.entityType')}</label>
        <input id="new-etype" class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm" bind:value={createEntityType} />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1" for="new-eid">{t('ledger.entityId')}</label>
        <input id="new-eid" class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm" bind:value={createEntityId} />
      </div>
    </div>
    <div class="flex justify-end gap-2 pt-2">
      <Button type="button" variant="outline" size="sm" onclick={() => (createOpen = false)}>{t('ledger.cancel')}</Button>
      <Button type="submit" variant="primary" size="sm" disabled={createSubmitting}>{t('ledger.save')}</Button>
    </div>
  </form>
</Modal>

<Modal bind:open={reverseOpen} title={t('ledger.reverseTitle')}>
  <form class="space-y-4" onsubmit={submitReverse}>
    <p class="text-xs text-muted-foreground">{t('ledger.reverseWarning')}</p>
    {#if reverseError}
      <div class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">{reverseError}</div>
    {/if}
    <div>
      <label class="block text-xs font-medium mb-1" for="rev-reason">{t('ledger.reverseReason')}</label>
      <input id="rev-reason" class="w-full h-9 rounded-md border border-input bg-background px-3 text-sm" bind:value={reverseReason} required />
    </div>
    <div class="flex justify-end gap-2 pt-2">
      <Button type="button" variant="outline" size="sm" onclick={() => (reverseOpen = false)}>{t('ledger.cancel')}</Button>
      <Button type="submit" variant="danger" size="sm" disabled={reverseSubmitting}>{t('ledger.confirmReverse')}</Button>
    </div>
  </form>
</Modal>
