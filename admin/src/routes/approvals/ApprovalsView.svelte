<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import type {
    ApiResponse,
    WorkflowApproval,
    WorkflowApprovalStatus,
  } from '$lib/api/types';
  import { auth } from '$lib/stores/auth.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import { t } from '$lib/i18n/index.svelte';

  let approvals = $state<WorkflowApproval[]>([]);
  let loading = $state(true);
  let errorMessage = $state('');
  let errorRequestId = $state('');

  let filterStatus = $state<string>('pending');
  let scopeMode = $state<'eligible' | 'all'>('eligible');

  let selectedApproval = $state<WorkflowApproval | null>(null);
  let detailOpen = $state(false);
  let detailLoading = $state(false);

  let decideOpen = $state(false);
  let decideAction = $state<'approve' | 'reject'>('approve');
  let decideTarget = $state<WorkflowApproval | null>(null);
  let decideComment = $state('');
  let decideError = $state('');
  let decideRequestId = $state('');
  let submitting = $state(false);

  const isAdmin = $derived(auth.user?.role === 'admin');

  function captureError(err: any, fallbackKey: 'approvals.errorLoad' | 'approvals.errorAction') {
    errorMessage = err?.message || t(fallbackKey);
    errorRequestId = err?.requestId || err?.request_id || '';
  }

  async function loadApprovals() {
    loading = true;
    errorMessage = '';
    errorRequestId = '';
    try {
      const params = new URLSearchParams({ limit: '50', status: filterStatus });
      if (isAdmin && scopeMode === 'all') {
        params.set('scope', 'all');
      }
      const res = await api.get<ApiResponse<{ approvals: WorkflowApproval[] }>>(
        `/api/v1/admin/approvals?${params.toString()}`,
      );
      approvals = Array.isArray(res?.data?.approvals) ? res.data.approvals : [];
    } catch (err: any) {
      captureError(err, 'approvals.errorLoad');
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void loadApprovals();
    if (schema.modules['realtime'] !== true || typeof EventSource === 'undefined') {
      return;
    }
    const source = new EventSource('/api/v1/realtime/events?channels=staff:approvals');
    const onEvent = () => {
      void loadApprovals();
      window.dispatchEvent(new CustomEvent('hydro:sidebar-data:refresh'));
    };
    source.addEventListener('staff:approvals', onEvent);
    return () => {
      source.removeEventListener('staff:approvals', onEvent);
      source.close();
    };
  });

  function statusVariant(status: WorkflowApprovalStatus): 'success' | 'danger' | 'warning' | 'secondary' {
    switch (status) {
      case 'approved':
        return 'success';
      case 'rejected':
      case 'expired':
        return 'danger';
      case 'pending':
        return 'warning';
      default:
        return 'secondary';
    }
  }

  function statusLabel(status: WorkflowApprovalStatus): string {
    switch (status) {
      case 'pending':
        return t('approvals.filter.pending');
      case 'approved':
        return t('approvals.filter.approved');
      case 'rejected':
        return t('approvals.filter.rejected');
      case 'expired':
        return t('approvals.filter.expired');
      default:
        return String(status || '-');
    }
  }

  function formatTimestamp(iso?: string | null): string {
    if (!iso) return '-';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString();
  }

  function summaryEntries(item: WorkflowApproval): Array<[string, string]> {
    if (!item.summary) return [];
    return Object.entries(item.summary).map(([k, v]) => [k, typeof v === 'string' ? v : JSON.stringify(v)]);
  }

  async function inspectApproval(item: WorkflowApproval) {
    selectedApproval = item;
    detailOpen = true;
    detailLoading = true;
    try {
      const qs = isAdmin && scopeMode === 'all' ? '?scope=all' : '';
      const res = await api.get<ApiResponse<{ approval: WorkflowApproval }>>(
        `/api/v1/admin/approvals/${encodeURIComponent(item.id)}${qs}`,
      );
      if (res?.data?.approval) {
        selectedApproval = res.data.approval;
      }
    } catch (err: any) {
      captureError(err, 'approvals.errorLoad');
    } finally {
      detailLoading = false;
    }
  }

  function openDecideModal(item: WorkflowApproval, action: 'approve' | 'reject') {
    decideTarget = item;
    decideAction = action;
    decideComment = '';
    decideError = '';
    decideRequestId = '';
    decideOpen = true;
  }

  function makeIdempotencyKey(): string {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
      return `app-${crypto.randomUUID()}`;
    }
    return `app-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  }

  async function submitDecision(e: SubmitEvent) {
    e.preventDefault();
    if (!decideTarget) return;
    if (decideAction === 'reject' && decideTarget.require_comment_on_reject && !decideComment.trim()) {
      decideError = t('approvals.commentRequired');
      return;
    }
    submitting = true;
    decideError = '';
    decideRequestId = '';
    try {
      const endpoint = `/api/v1/admin/approvals/${encodeURIComponent(decideTarget.id)}/${decideAction}`;
      await api.post(
        endpoint,
        {
          comment: decideComment.trim(),
          version: decideTarget.version,
        },
        {
          headers: {
            'Idempotency-Key': makeIdempotencyKey(),
          },
        },
      );
      decideOpen = false;
      detailOpen = false;
      await loadApprovals();
      if (typeof window !== 'undefined') {
        window.dispatchEvent(new CustomEvent('hydro:sidebar-data:refresh'));
      }
    } catch (err: any) {
      decideError = err?.message || t('approvals.errorAction');
      decideRequestId = err?.requestId || err?.request_id || '';
    } finally {
      submitting = false;
    }
  }
</script>

<div class="flex w-full flex-col gap-5">
  <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
    <div>
      <h1 class="text-2xl font-semibold tracking-tight">{t('approvals.title')}</h1>
      <p class="mt-1 text-sm text-muted-foreground">{t('approvals.subtitle')}</p>
    </div>
    <div class="flex flex-wrap items-center gap-2">
      {#if isAdmin}
        <select
          aria-label={t('approvals.scopeLabel')}
          bind:value={scopeMode}
          onchange={() => void loadApprovals()}
          class="h-9 rounded-md border border-border bg-card px-2.5 text-sm text-foreground"
        >
          <option value="eligible">{t('approvals.scope.eligible')}</option>
          <option value="all">{t('approvals.scope.all')}</option>
        </select>
      {/if}
      <Button variant="outline" size="sm" onclick={() => void loadApprovals()}>
        <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
          <path d="M21 12a9 9 0 0 0-9-9 9.75 9.75 0 0 0-6.74 2.74L3 8" />
          <path d="M3 3v5h5" />
          <path d="M3 12a9 9 0 0 0 9 9 9.75 9.75 0 0 0 6.74-2.74L21 16" />
          <path d="M16 16h5v5" />
        </svg>
        <span>{t('approvals.refresh')}</span>
      </Button>
    </div>
  </div>

  <div class="flex max-w-full items-center gap-1.5 overflow-x-auto border-b border-border pb-3">
    {#each ['pending', 'approved', 'rejected', 'expired', 'all'] as statusOpt}
      <button
        type="button"
        onclick={() => { filterStatus = statusOpt; void loadApprovals(); }}
        class="shrink-0 whitespace-nowrap rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors cursor-pointer {filterStatus === statusOpt ? 'bg-primary text-primary-foreground shadow-xs' : 'border border-border/80 bg-card text-muted-foreground hover:bg-muted hover:text-foreground'}"
      >
        {t(`approvals.filter.${statusOpt}` as any)}
      </button>
    {/each}
  </div>

  {#if errorMessage}
    <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm text-destructive">
      <p class="font-medium">{errorMessage}</p>
      {#if errorRequestId}
        <p class="mt-0.5 text-xs opacity-80">{t('workflows.requestId', { id: errorRequestId })}</p>
      {/if}
    </div>
  {/if}

  {#if loading}
    <div class="flex min-h-[220px] items-center justify-center rounded-2xl border border-border/80 bg-card hydro-card">
      <PageSpinner />
    </div>
  {:else if approvals.length === 0}
    <div class="rounded-2xl border border-border/80 bg-card px-6 py-12 text-center text-sm text-muted-foreground hydro-card">
      {t('approvals.empty')}
    </div>
  {:else}
    <div class="flex flex-col gap-3">
      {#each approvals as item (item.id)}
        {@const entries = summaryEntries(item)}
        <div class="rounded-2xl border border-border/80 bg-card p-5 hydro-card transition-colors hover:border-primary/30">
          <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
            <div class="min-w-0 space-y-1.5">
              <div class="flex flex-wrap items-center gap-2">
                <h2 class="text-base font-semibold text-foreground">{item.title}</h2>
                <Badge variant={statusVariant(item.status)}>{statusLabel(item.status)}</Badge>
                <span class="rounded border border-border bg-muted/50 px-2 py-0.5 text-[11px] font-mono text-muted-foreground">
                  {item.workflow_id} · {item.step_id}
                </span>
              </div>
              <div class="flex flex-wrap items-center gap-3 text-xs text-muted-foreground tabular-nums">
                <span>{t('approvals.quorum', { approved: item.approved_count, required: item.min_approvals })}</span>
                {#if item.expires_at}
                  <span>{t('approvals.expiresAt', { time: formatTimestamp(item.expires_at) })}</span>
                {/if}
                {#if item.decided_by}
                  <span>{t('approvals.decidedBy', { user: item.decided_by })}</span>
                {/if}
              </div>
              {#if entries.length > 0}
                <div class="flex w-full min-w-0 flex-col gap-1.5 pt-1">
                  {#each entries as [key, val]}
                    <div class="min-w-0 max-w-full rounded-md border border-border bg-background px-2.5 py-1.5 text-xs">
                      <span class="font-medium text-muted-foreground">{key}:</span>
                      {#if val.length > 80}
                        <pre class="mt-1 max-h-40 max-w-full overflow-auto whitespace-pre-wrap break-all rounded bg-muted/40 p-2 font-mono text-[11px] text-foreground">{val}</pre>
                      {:else}
                        <span class="ml-1 break-all font-mono text-foreground">{val}</span>
                      {/if}
                    </div>
                  {/each}
                </div>
              {/if}
            </div>

            <div class="flex shrink-0 flex-wrap items-center gap-2">
              <Button variant="outline" size="sm" onclick={() => void inspectApproval(item)}>
                {t('approvals.inspect')}
              </Button>
              {#if item.status === 'pending' && item.can_decide !== false}
                <Button variant="primary" size="sm" onclick={() => openDecideModal(item, 'approve')}>
                  {t('approvals.approve')}
                </Button>
                <Button variant="danger" size="sm" onclick={() => openDecideModal(item, 'reject')}>
                  {t('approvals.reject')}
                </Button>
              {/if}
            </div>
          </div>
        </div>
      {/each}
    </div>
  {/if}
</div>

<Modal open={detailOpen} title={selectedApproval?.title || t('approvals.inspect')} onclose={() => { detailOpen = false; }}>
  {#if detailLoading && !selectedApproval}
    <div class="flex justify-center py-6"><PageSpinner /></div>
  {:else if selectedApproval}
    <div class="space-y-4 text-sm">
      <div class="flex flex-wrap items-center gap-2">
        <Badge variant={statusVariant(selectedApproval.status)}>{statusLabel(selectedApproval.status)}</Badge>
        <span class="font-mono text-xs text-muted-foreground">{selectedApproval.run_id}</span>
      </div>

      <div>
        <h3 class="mb-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t('approvals.summaryTitle')}</h3>
        <pre class="max-h-56 overflow-auto rounded-lg border border-border bg-muted/40 p-3 text-xs font-mono">{JSON.stringify(selectedApproval.summary ?? {}, null, 2)}</pre>
      </div>

      <div>
        <h3 class="mb-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t('approvals.historyTitle')}</h3>
        {#if !selectedApproval.decisions || selectedApproval.decisions.length === 0}
          <p class="text-xs text-muted-foreground">{t('approvals.noDecisions')}</p>
        {:else}
          <div class="space-y-2">
            {#each selectedApproval.decisions as dec (dec.id)}
              <div class="rounded-lg border border-border bg-background p-2.5 text-xs">
                <div class="flex items-center justify-between gap-2">
                  <span class="font-semibold">{dec.user_id} · {dec.decision}</span>
                  <span class="text-muted-foreground">{formatTimestamp(dec.created_at)}</span>
                </div>
                {#if dec.comment}
                  <p class="mt-1 text-muted-foreground">{dec.comment}</p>
                {/if}
              </div>
            {/each}
          </div>
        {/if}
      </div>

      {#if selectedApproval.status === 'pending' && selectedApproval.can_decide !== false}
        <div class="flex justify-end gap-2 pt-2 border-t border-border">
          <Button variant="danger" size="sm" onclick={() => openDecideModal(selectedApproval!, 'reject')}>
            {t('approvals.reject')}
          </Button>
          <Button variant="primary" size="sm" onclick={() => openDecideModal(selectedApproval!, 'approve')}>
            {t('approvals.approve')}
          </Button>
        </div>
      {/if}
    </div>
  {/if}
</Modal>

<Modal
  open={decideOpen}
  title={decideAction === 'approve' ? t('approvals.modalApproveTitle') : t('approvals.modalRejectTitle')}
  onclose={() => { decideOpen = false; }}
>
  <form onsubmit={submitDecision} class="space-y-4">
    {#if decideTarget}
      <p class="text-sm text-muted-foreground">{decideTarget.title}</p>
    {/if}
    <div class="space-y-1.5">
      <label for="approval-comment" class="block text-xs font-medium text-foreground">
        {t('approvals.commentLabel')}
        {#if decideAction === 'reject' && decideTarget?.require_comment_on_reject}
          <span class="text-destructive">*</span>
        {/if}
      </label>
      <textarea
        id="approval-comment"
        rows="3"
        bind:value={decideComment}
        placeholder={t('approvals.commentPlaceholder')}
        class="w-full rounded-md border border-border bg-background px-3 py-2 text-sm text-foreground focus:outline-none focus:ring-2 focus:ring-ring"
      ></textarea>
    </div>

    {#if decideError}
      <div class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
        <p>{decideError}</p>
        {#if decideRequestId}
          <p class="mt-0.5 opacity-80">{t('workflows.requestId', { id: decideRequestId })}</p>
        {/if}
      </div>
    {/if}

    <div class="flex justify-end gap-2">
      <Button variant="outline" size="sm" type="button" onclick={() => { decideOpen = false; }}>
        {t('workflows.cancel')}
      </Button>
      <Button
        variant={decideAction === 'reject' ? 'danger' : 'primary'}
        size="sm"
        type="submit"
        disabled={submitting}
      >
        {submitting ? t('approvals.submitting') : decideAction === 'approve' ? t('approvals.approve') : t('approvals.reject')}
      </Button>
    </div>
  </form>
</Modal>
