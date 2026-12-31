<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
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
  import { i18n, t } from '$lib/i18n/index.svelte';
  import { router } from '$lib/router.svelte';
  import WorkflowEditorView from './WorkflowEditorView.svelte';
  import { WORKFLOW_TEMPLATES, getActionMeta } from './workflowGraph';

  interface Props {
    workflowId?: string;
  }

  let { workflowId }: Props = $props();

  let definitions = $state<WorkflowDefinition[]>([]);
  let runs = $state<WorkflowRun[]>([]);
  let loading = $state(true);
  let errorMessage = $state('');
  let errorRequestId = $state('');

  let statusFilterTab = $state<'all' | 'on' | 'paused'>('all');
  let searchQuery = $state('');
  let filterWorkflow = $state('');
  let filterStatus = $state('');
  let togglingId = $state<string | null>(null);

  let createModalOpen = $state(false);
  let newName = $state('');
  let newId = $state('');
  let newIdTouched = $state(false);
  let selectedTemplateId = $state<string>('chase_quiet_leads');
  let creating = $state(false);
  let createError = $state('');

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
    if (workflowId) return;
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
    if (!workflowId) {
      void loadAll();
    }
  });

  const tabCounts = $derived.by(() => {
    let on = 0;
    let paused = 0;
    for (const d of definitions) {
      if (d.enabled !== false) on += 1;
      else paused += 1;
    }
    return { all: definitions.length, on, paused };
  });

  const visibleDefinitions = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    return definitions.filter((def) => {
      if (statusFilterTab === 'on' && def.enabled === false) return false;
      if (statusFilterTab === 'paused' && def.enabled !== false) return false;
      if (!q) return true;
      return (
        def.id.toLowerCase().includes(q) ||
        (def.name || '').toLowerCase().includes(q) ||
        (def.description || '').toLowerCase().includes(q)
      );
    });
  });

  function slugifyWorkflowId(val: string): string {
    const clean = val
      .toLowerCase()
      .replace(/[^a-z0-9_-]+/g, '_')
      .replace(/^[^a-z]+/, '')
      .replace(/_+$/g, '')
      .slice(0, 62);
    return clean || 'workflow_1';
  }

  function openCreateModal() {
    newName = '';
    newId = '';
    newIdTouched = false;
    selectedTemplateId = 'chase_quiet_leads';
    createError = '';
    createModalOpen = true;
  }

  async function submitCreate() {
    createError = '';
    const finalId = (newId || slugifyWorkflowId(newName)).trim();
    if (!/^[a-z][a-z0-9_-]{0,62}$/.test(finalId)) {
      createError = t('workflows.idHint');
      return;
    }
    const tpl = WORKFLOW_TEMPLATES.find((item) => item.id === selectedTemplateId);
    const body: Record<string, unknown> = tpl
      ? {
          id: finalId,
          name: newName.trim() || tpl.name,
          description: tpl.description,
          trigger: tpl.definition.trigger,
          steps: tpl.definition.steps,
        }
      : {
          id: finalId,
          name: newName.trim() || finalId,
          trigger: { manual: true },
          steps: [{ id: 'step_1', label: 'Wait', action: 'delay', duration: '5m', ui: { x: 64, y: 240 } }],
        };

    creating = true;
    try {
      await api.post('/api/v1/admin/workflows', body);
      createModalOpen = false;
      router.navigate(`/workflows/${encodeURIComponent(finalId)}`);
    } catch (err: any) {
      createError = err?.message || t('workflows.errorAction');
    } finally {
      creating = false;
    }
  }

  async function toggleDefinition(def: WorkflowDefinition) {
    if (def.read_only) return;
    const enabling = def.enabled === false;
    const ok = await confirmAction({
      title: enabling ? t('workflows.confirm.enableTitle') : t('workflows.confirm.disableTitle'),
      description: enabling
        ? t('workflows.confirm.enableDesc', { name: def.name || def.id })
        : t('workflows.confirm.disableDesc', { name: def.name || def.id }),
      confirmLabel: enabling ? t('members.enable') : t('members.disable'),
      cancelLabel: t('common.cancel'),
      variant: enabling ? 'primary' : 'destructive',
    });
    if (!ok) return;
    togglingId = def.id;
    clearError();
    try {
      await api.post(`/api/v1/admin/workflows/${encodeURIComponent(def.id)}/toggle`, {
        enabled: enabling,
      });
      await loadAll();
    } catch (err: any) {
      captureError(err, 'workflows.errorAction');
    } finally {
      togglingId = null;
    }
  }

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

{#if workflowId}
  <WorkflowEditorView {workflowId} />
{:else}
<div class="space-y-6">
  <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
    <div>
      <h1 class="text-2xl font-semibold tracking-tight text-foreground">{t('workflows.title')}</h1>
      <p class="text-sm text-muted-foreground mt-1">{t('workflows.subtitle')}</p>
    </div>
    <div class="flex flex-wrap items-center gap-2">
      <Button variant="outline" size="sm" onclick={() => void loadAll()} disabled={loading}>
        <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
          <path d="M21 3v5h-5" />
        </svg>
        <span>{t('workflows.refresh')}</span>
      </Button>
      <Button variant="primary" size="sm" onclick={openCreateModal}>
        + {t('workflows.newWorkflow')}
      </Button>
    </div>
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
      <div class="flex flex-col gap-2.5 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-1 rounded-lg border border-border bg-card p-1 w-fit">
          <button
            type="button"
            onclick={() => { statusFilterTab = 'all'; }}
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors {statusFilterTab === 'all' ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('workflows.tab.all')} {tabCounts.all}
          </button>
          <button
            type="button"
            onclick={() => { statusFilterTab = 'on'; }}
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors {statusFilterTab === 'on' ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('workflows.tab.on')} {tabCounts.on}
          </button>
          <button
            type="button"
            onclick={() => { statusFilterTab = 'paused'; }}
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors {statusFilterTab === 'paused' ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:text-foreground'}"
          >
            {t('workflows.tab.paused')} {tabCounts.paused}
          </button>
        </div>
        <input
          type="text"
          bind:value={searchQuery}
          placeholder={t('workflows.searchPlaceholder')}
          class="h-8 w-full sm:w-64 rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
        />
      </div>

      {#if visibleDefinitions.length === 0}
        <div class="rounded-xl border border-dashed border-border bg-card p-6 text-center text-sm text-muted-foreground">
          {t('workflows.emptyDefinitions')}
        </div>
      {:else}
        <div class="grid gap-3 md:grid-cols-2 lg:grid-cols-3">
          {#each visibleDefinitions as def (def.id)}
            {@const issuesCount = def.issues_count ?? def.issues?.length ?? 0}
            <div class="rounded-xl border border-border bg-card p-4 flex flex-col justify-between gap-3 shadow-xs hover:border-foreground/25 transition-colors">
              <div class="space-y-2.5">
                <div class="flex items-start justify-between gap-2">
                  <button
                    type="button"
                    onclick={() => router.navigate(`/workflows/${encodeURIComponent(def.id)}`)}
                    class="text-left min-w-0 group"
                  >
                    <h3 class="truncate text-sm font-semibold text-foreground group-hover:text-primary transition-colors">{def.name || def.id}</h3>
                    <p class="truncate text-xs font-mono text-muted-foreground">{def.id}</p>
                  </button>
                  <div class="flex items-center gap-1.5 shrink-0">
                    {#if def.read_only}
                      <Badge variant="outline" size="sm">YAML</Badge>
                    {:else}
                      <button
                        type="button"
                        role="switch"
                        aria-checked={def.enabled !== false}
                        aria-label={def.id}
                        disabled={togglingId === def.id || def.published_version === 0}
                        onclick={() => void toggleDefinition(def)}
                        class="inline-flex items-center gap-1 rounded-full border border-border px-1.5 py-0.5 text-[10px] font-medium disabled:opacity-50"
                      >
                        <span class="size-2 rounded-full {def.enabled !== false ? 'bg-emerald-500' : 'bg-muted-foreground/50'}"></span>
                        <span>{def.enabled !== false ? t('workflows.enabled') : t('workflows.disabled')}</span>
                      </button>
                    {/if}
                  </div>
                </div>
                {#if def.description}
                  <p class="line-clamp-2 text-xs text-muted-foreground">{def.description}</p>
                {/if}
                <!-- Step-Icon Chain -->
                <div class="flex flex-wrap items-center gap-1 pt-0.5">
                  <span class="inline-flex size-5 items-center justify-center rounded border border-amber-500/30 bg-amber-500/10 text-amber-500" title={t('workflows.triggerBadge')}>
                    <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"></polygon></svg>
                  </span>
                  {#each (def.steps || []).slice(0, 5) as st (st.id)}
                    {@const meta = getActionMeta(st.action)}
                    <span class="text-[10px] text-muted-foreground">→</span>
                    <span class="inline-flex size-5 items-center justify-center rounded border text-[9px] font-bold {meta.accentClass}" title={st.id}>
                      {meta.badgeText}
                    </span>
                  {/each}
                  {#if (def.steps?.length || 0) > 5}
                    <span class="text-[10px] text-muted-foreground">+{(def.steps?.length || 0) - 5}</span>
                  {/if}
                </div>
                <div class="flex flex-wrap gap-1.5">
                  {#each formatTriggerBadges(def) as trig}
                    <Badge variant="outline" size="sm">{trig}</Badge>
                  {/each}
                  {#if issuesCount > 0}
                    <Badge variant="danger" size="sm">{t('workflows.toFix', { count: issuesCount })}</Badge>
                  {/if}
                </div>
              </div>
              <div class="pt-2 border-t border-border/60 flex items-center justify-between gap-2">
                <Button variant="ghost" size="sm" onclick={() => router.navigate(`/workflows/${encodeURIComponent(def.id)}`)}>
                  {t('workflows.openEditor')}
                </Button>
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

<!-- Create Workflow Modal -->
<Modal
  bind:open={createModalOpen}
  title={t('workflows.createTitle')}
  description={t('workflows.createSubtitle')}
  size="md"
  onclose={() => { createModalOpen = false; }}
>
  <div class="space-y-4 text-xs">
    <div class="grid gap-3 sm:grid-cols-2">
      <div class="space-y-1">
        <label for="wf-new-name" class="font-medium text-foreground">{t('workflows.nameLabel')}</label>
        <input
          id="wf-new-name"
          type="text"
          bind:value={newName}
          placeholder="Chase quiet leads"
          oninput={() => { if (!newIdTouched) newId = slugifyWorkflowId(newName); }}
          class="h-8 w-full rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
        />
      </div>
      <div class="space-y-1">
        <label for="wf-new-id" class="font-medium text-foreground">{t('workflows.idLabel')}</label>
        <input
          id="wf-new-id"
          type="text"
          bind:value={newId}
          placeholder="chase_quiet_leads"
          oninput={() => { newIdTouched = true; }}
          class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground"
        />
      </div>
    </div>

    <div class="space-y-2">
      <div class="font-medium text-foreground">{t('workflows.createFromTemplate')}</div>
      <div class="space-y-2">
        {#each WORKFLOW_TEMPLATES as tpl (tpl.id)}
          <button
            type="button"
            onclick={() => { selectedTemplateId = tpl.id; }}
            class="w-full rounded-lg border p-2.5 text-left transition-colors {selectedTemplateId === tpl.id ? 'border-primary bg-primary/5' : 'border-border hover:bg-muted/40'}"
          >
            <div class="font-medium text-foreground">{i18n.locale === 'tr' ? tpl.nameTr : tpl.name}</div>
            <div class="text-[11px] text-muted-foreground">{i18n.locale === 'tr' ? tpl.descriptionTr : tpl.description}</div>
          </button>
        {/each}
        <button
          type="button"
          onclick={() => { selectedTemplateId = 'blank'; }}
          class="w-full rounded-lg border p-2.5 text-left transition-colors {selectedTemplateId === 'blank' ? 'border-primary bg-primary/5' : 'border-border hover:bg-muted/40'}"
        >
          <div class="font-medium text-foreground">{t('workflows.createBlank')}</div>
        </button>
      </div>
    </div>

    {#if createError}
      <p class="text-xs text-destructive">{createError}</p>
    {/if}
  </div>
  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" onclick={() => { createModalOpen = false; }}>{t('workflows.cancel')}</Button>
      <Button variant="primary" size="sm" onclick={() => void submitCreate()} disabled={creating}>
        {t('workflows.newWorkflow')}
      </Button>
    </div>
  {/snippet}
</Modal>

<!-- Trigger Run Modal -->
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

<!-- Run Inspect Modal -->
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
{/if}
