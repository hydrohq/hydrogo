<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import type {
    ApiResponse,
    WorkflowDefinition,
    WorkflowRun,
    WorkflowRunDetail,
    WorkflowStatus,
  } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import { t } from '$lib/i18n/index.svelte';

  let definitions = $state<WorkflowDefinition[]>([]);
  let runs = $state<WorkflowRun[]>([]);
  let loading = $state(true);
  let errorMessage = $state('');
  let errorRequestId = $state('');

  let filterWorkflow = $state('');
  let filterStatus = $state('');

  let triggerModalOpen = $state(false);
  let triggerTarget = $state<WorkflowDefinition | null>(null);
  let triggerPayloadText = $state('{}');
  let triggerError = $state('');
  let triggering = $state(false);

  let inspectModalOpen = $state(false);
  let inspectingRun = $state<WorkflowRunDetail | null>(null);
  let inspectLoading = $state(false);
  let replayingId = $state<string | null>(null);

  function captureError(err: any, fallbackKey: 'workflows.errorLoad' | 'workflows.errorAction') {
    errorMessage = err?.message || t(fallbackKey);
    errorRequestId = err?.requestId || err?.request_id || '';
  }

  function clearError() {
    errorMessage = '';
    errorRequestId = '';
  }

  async function loadAll() {
    loading = true;
    clearError();
    try {
      const params = new URLSearchParams({ limit: '50' });
      if (filterWorkflow) params.set('workflow_id', filterWorkflow);
      if (filterStatus) params.set('status', filterStatus);

      const [defsRes, runsRes] = await Promise.all([
        api.get<ApiResponse<{ workflows: WorkflowDefinition[] }>>('/api/v1/admin/workflows'),
        api.get<ApiResponse<{ runs: WorkflowRun[] }>>(`/api/v1/admin/workflows/runs?${params.toString()}`),
      ]);
      definitions = Array.isArray(defsRes?.data?.workflows) ? defsRes.data.workflows : [];
      runs = Array.isArray(runsRes?.data?.runs) ? runsRes.data.runs : [];
    } catch (err: any) {
      captureError(err, 'workflows.errorLoad');
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void loadAll();
  });

  function statusVariant(status: WorkflowStatus): 'success' | 'danger' | 'warning' | 'info' | 'secondary' {
    switch (status) {
      case 'completed':
        return 'success';
      case 'failed':
        return 'danger';
      case 'waiting':
      case 'waiting_approval':
      case 'pending':
        return 'warning';
      case 'running':
        return 'info';
      case 'skipped':
        return 'secondary';
      default:
        return 'secondary';
    }
  }

  function statusLabel(status: WorkflowStatus): string {
    switch (status) {
      case 'pending':
        return t('workflows.status.pending');
      case 'running':
        return t('workflows.status.running');
      case 'waiting':
        return t('workflows.status.waiting');
      case 'waiting_approval':
        return t('workflows.status.waiting_approval');
      case 'skipped':
        return t('workflows.status.skipped');
      case 'completed':
        return t('workflows.status.completed');
      case 'failed':
        return t('workflows.status.failed');
      case 'cancelled':
        return t('workflows.status.cancelled');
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

  function formatTriggerBadges(def: WorkflowDefinition): string[] {
    const items: string[] = [];
    if (def.trigger?.event) items.push(`event:${def.trigger.event}`);
    if (def.trigger?.cron) items.push(`cron:${def.trigger.cron}`);
    if (def.trigger?.manual) items.push(t('workflows.trigger.manual'));
    return items;
  }

  function openTriggerModal(def: WorkflowDefinition) {
    triggerTarget = def;
    triggerPayloadText = '{}';
    triggerError = '';
    triggerModalOpen = true;
  }

  async function submitTrigger() {
    if (!triggerTarget) return;
    triggerError = '';
    let parsed: Record<string, unknown> = {};
    const trimmed = triggerPayloadText.trim();
    if (trimmed !== '') {
      try {
        const val = JSON.parse(trimmed);
        if (!val || typeof val !== 'object' || Array.isArray(val)) {
          triggerError = t('workflows.payloadInvalid');
          return;
        }
        parsed = val as Record<string, unknown>;
      } catch {
        triggerError = t('workflows.payloadInvalid');
        return;
      }
    }

    triggering = true;
    clearError();
    try {
      await api.post(`/api/v1/admin/workflows/${encodeURIComponent(triggerTarget.id)}/trigger`, parsed);
      triggerModalOpen = false;
      await loadAll();
    } catch (err: any) {
      captureError(err, 'workflows.errorAction');
    } finally {
      triggering = false;
    }
  }

  async function openInspector(run: WorkflowRun) {
    inspectModalOpen = true;
    inspectLoading = true;
    inspectingRun = null;
    clearError();
    try {
      const res = await api.get<ApiResponse<WorkflowRunDetail>>(`/api/v1/admin/workflows/runs/${encodeURIComponent(run.id)}`);
      inspectingRun = res?.data ?? null;
    } catch (err: any) {
      captureError(err, 'workflows.errorLoad');
      inspectModalOpen = false;
    } finally {
      inspectLoading = false;
    }
  }

  async function replayRun(run: WorkflowRun) {
    replayingId = run.id;
    clearError();
    try {
      await api.post(`/api/v1/admin/workflows/runs/${encodeURIComponent(run.id)}/replay`, {});
      await loadAll();
      if (inspectingRun?.run?.id === run.id) {
        await openInspector(run);
      }
    } catch (err: any) {
      captureError(err, 'workflows.errorAction');
    } finally {
      replayingId = null;
    }
  }
</script>

<div class="space-y-6">
  <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
    <div>
      <h1 class="text-2xl font-semibold tracking-tight text-foreground">{t('workflows.title')}</h1>
      <p class="text-sm text-muted-foreground mt-1">{t('workflows.subtitle')}</p>
    </div>
    <Button variant="outline" size="sm" onclick={() => void loadAll()} disabled={loading}>
      <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
        <path d="M21 3v5h-5" />
      </svg>
      <span>{t('workflows.refresh')}</span>
    </Button>
  </div>

  {#if errorMessage}
    <div role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm text-destructive flex flex-col gap-1">
      <span class="font-medium">{errorMessage}</span>
      {#if errorRequestId}
        <span class="text-xs font-mono opacity-80">{t('workflows.requestId', { id: errorRequestId })}</span>
      {/if}
    </div>
  {/if}

  {#if loading && definitions.length === 0 && runs.length === 0}
    <div class="py-12 flex justify-center">
      <PageSpinner />
    </div>
  {:else}
    <!-- Definitions -->
    <section class="space-y-3">
      <h2 class="text-sm font-semibold text-foreground uppercase tracking-wider">{t('workflows.definitions')}</h2>
      {#if definitions.length === 0}
        <div class="rounded-xl border border-dashed border-border bg-card p-6 text-center text-sm text-muted-foreground">
          {t('workflows.emptyDefinitions')}
        </div>
      {:else}
        <div class="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
          {#each definitions as def (def.id)}
            <div class="rounded-xl border border-border bg-card p-4 flex flex-col justify-between gap-3 shadow-xs">
              <div class="space-y-2">
                <div class="flex items-start justify-between gap-2">
                  <div>
                    <h3 class="text-sm font-semibold text-foreground">{def.name || def.id}</h3>
                    <p class="text-xs font-mono text-muted-foreground">{def.id}</p>
                  </div>
                  <Badge variant={def.enabled !== false ? 'success' : 'secondary'} size="sm">
                    {def.enabled !== false ? t('workflows.enabled') : t('workflows.disabled')}
                  </Badge>
                </div>
                {#if def.description}
                  <p class="text-xs text-muted-foreground">{def.description}</p>
                {/if}
                <div class="flex flex-wrap gap-1.5 pt-1">
                  {#each formatTriggerBadges(def) as trig}
                    <Badge variant="outline" size="sm">{trig}</Badge>
                  {/each}
                  <Badge variant="info" size="sm">{t('workflows.stepsCount', { count: def.steps?.length || 0 })}</Badge>
                </div>
              </div>
              <div class="pt-2 border-t border-border/60 flex justify-end">
                <Button variant="outline" size="sm" onclick={() => openTriggerModal(def)} disabled={def.enabled === false}>
                  <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <polygon points="6 3 20 12 6 21 6 3" />
                  </svg>
                  <span>{t('workflows.trigger')}</span>
                </Button>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </section>

    <!-- Runs -->
    <section class="space-y-3">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <h2 class="text-sm font-semibold text-foreground uppercase tracking-wider">{t('workflows.runs')}</h2>
        <div class="flex flex-wrap items-center gap-2">
          <select
            aria-label={t('workflows.filterWorkflow')}
            bind:value={filterWorkflow}
            onchange={() => void loadAll()}
            class="h-8 rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
          >
            <option value="">{t('workflows.filterWorkflowAll')}</option>
            {#each definitions as def (def.id)}
              <option value={def.id}>{def.id}</option>
            {/each}
          </select>
          <select
            aria-label={t('workflows.filterStatus')}
            bind:value={filterStatus}
            onchange={() => void loadAll()}
            class="h-8 rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
          >
            <option value="">{t('workflows.filterStatusAll')}</option>
            <option value="pending">{t('workflows.status.pending')}</option>
            <option value="running">{t('workflows.status.running')}</option>
            <option value="waiting">{t('workflows.status.waiting')}</option>
            <option value="completed">{t('workflows.status.completed')}</option>
            <option value="failed">{t('workflows.status.failed')}</option>
          </select>
        </div>
      </div>

      {#if runs.length === 0}
        <div class="rounded-xl border border-dashed border-border bg-card p-6 text-center text-sm text-muted-foreground">
          {t('workflows.emptyRuns')}
        </div>
      {:else}
        <div class="rounded-xl border border-border bg-card overflow-x-auto shadow-xs">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-border bg-muted/40 text-muted-foreground">
              <tr>
                <th class="px-4 py-2.5 font-medium">{t('workflows.col.id')}</th>
                <th class="px-4 py-2.5 font-medium">{t('workflows.col.workflow')}</th>
                <th class="px-4 py-2.5 font-medium">{t('workflows.col.trigger')}</th>
                <th class="px-4 py-2.5 font-medium">{t('workflows.col.status')}</th>
                <th class="px-4 py-2.5 font-medium">{t('workflows.col.step')}</th>
                <th class="px-4 py-2.5 font-medium">{t('workflows.col.attempts')}</th>
                <th class="px-4 py-2.5 font-medium">{t('workflows.col.updated')}</th>
                <th class="px-4 py-2.5 font-medium text-right">{t('workflows.col.actions')}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border/60">
              {#each runs as run (run.id)}
                <tr class="hover:bg-muted/30 transition-colors">
                  <td class="px-4 py-2.5 font-mono text-foreground">{run.id}</td>
                  <td class="px-4 py-2.5 font-medium text-foreground">{run.workflow_id}</td>
                  <td class="px-4 py-2.5 text-muted-foreground">{run.trigger_topic || '-'}</td>
                  <td class="px-4 py-2.5">
                    <Badge variant={statusVariant(run.status)} size="sm">{statusLabel(run.status)}</Badge>
                  </td>
                  <td class="px-4 py-2.5 font-mono text-muted-foreground">{run.current_step_id || '-'}</td>
                  <td class="px-4 py-2.5 text-muted-foreground">{run.attempts}</td>
                  <td class="px-4 py-2.5 text-muted-foreground whitespace-nowrap">{formatTimestamp(run.updated_at)}</td>
                  <td class="px-4 py-2.5 text-right whitespace-nowrap">
                    <div class="inline-flex items-center gap-1.5">
                      {#if run.status === 'failed'}
                        <Button
                          variant="outline"
                          size="sm"
                          onclick={() => void replayRun(run)}
                          disabled={replayingId === run.id}
                        >
                          {replayingId === run.id ? t('workflows.replaying') : t('workflows.replay')}
                        </Button>
                      {/if}
                      <Button variant="ghost" size="sm" onclick={() => void openInspector(run)}>
                        {t('workflows.inspect')}
                      </Button>
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>
  {/if}
</div>

<Modal
  bind:open={triggerModalOpen}
  title={triggerTarget ? `${t('workflows.triggerTitle')}: ${triggerTarget.id}` : t('workflows.triggerTitle')}
  description={t('workflows.triggerHelp')}
  size="md"
  onclose={() => { triggerModalOpen = false; }}
>
  <div class="space-y-3">
    <label for="workflow-trigger-payload" class="block text-xs font-medium text-foreground">
      {t('workflows.payloadLabel')}
    </label>
    <textarea
      id="workflow-trigger-payload"
      bind:value={triggerPayloadText}
      rows="6"
      class="w-full rounded-md border border-border bg-background p-2.5 font-mono text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-primary"
    ></textarea>
    {#if triggerError}
      <p class="text-xs text-destructive">{triggerError}</p>
    {/if}
  </div>
  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" onclick={() => { triggerModalOpen = false; }}>{t('workflows.cancel')}</Button>
      <Button variant="primary" size="sm" onclick={() => void submitTrigger()} disabled={triggering}>
        {triggering ? t('workflows.triggering') : t('workflows.startRun')}
      </Button>
    </div>
  {/snippet}
</Modal>

<Modal
  bind:open={inspectModalOpen}
  title={inspectingRun ? `${t('workflows.inspectorTitle')} — ${inspectingRun.run.id}` : t('workflows.inspectorTitle')}
  size="2xl"
  onclose={() => { inspectModalOpen = false; }}
>
  {#if inspectLoading}
    <div class="py-8 flex justify-center">
      <PageSpinner />
    </div>
  {:else if inspectingRun}
    <div class="space-y-4">
      <div class="flex flex-wrap items-center gap-2 text-xs">
        <Badge variant={statusVariant(inspectingRun.run.status)}>{statusLabel(inspectingRun.run.status)}</Badge>
        <span class="font-mono text-muted-foreground">{inspectingRun.run.workflow_id}</span>
        {#if inspectingRun.run.last_error}
          <span class="text-destructive">{inspectingRun.run.last_error}</span>
        {/if}
      </div>

      <div>
        <h4 class="text-xs font-semibold text-muted-foreground uppercase mb-1">{t('workflows.payloadJson')}</h4>
        <pre class="rounded-lg border border-border bg-muted/40 p-2.5 font-mono text-[11px] overflow-x-auto">{inspectingRun.run.payload_json || '{}'}</pre>
      </div>

      <div class="space-y-2">
        <h4 class="text-xs font-semibold text-muted-foreground uppercase">{t('workflows.stepsTimeline')}</h4>
        {#if !inspectingRun.steps || inspectingRun.steps.length === 0}
          <p class="text-xs text-muted-foreground">{t('workflows.noSteps')}</p>
        {:else}
          <div class="space-y-2">
            {#each inspectingRun.steps as step (step.id)}
              <div class="rounded-lg border border-border bg-background p-3 space-y-1.5 text-xs">
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-2">
                    <span class="font-mono font-semibold text-foreground">{step.step_id}</span>
                    <Badge variant="outline" size="sm">{step.action}</Badge>
                    <Badge variant={statusVariant(step.status)} size="sm">{statusLabel(step.status)}</Badge>
                  </div>
                  <span class="text-muted-foreground">{t('workflows.attempt', { attempt: step.attempt })}</span>
                </div>
                {#if step.last_error}
                  <p class="text-destructive">{step.last_error}</p>
                {/if}
                {#if step.output_json && step.output_json !== '{}'}
                  <div>
                    <span class="text-[11px] text-muted-foreground">{t('workflows.outputJson')}</span>
                    <pre class="mt-1 rounded border border-border bg-muted/30 p-2 font-mono text-[11px] overflow-x-auto">{step.output_json}</pre>
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        {/if}
      </div>
    </div>
  {/if}
  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <Button variant="outline" size="sm" onclick={() => { inspectModalOpen = false; }}>{t('workflows.close')}</Button>
    </div>
  {/snippet}
</Modal>
