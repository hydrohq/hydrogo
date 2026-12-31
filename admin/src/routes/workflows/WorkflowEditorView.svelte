<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import type {
    ApiResponse,
    WorkflowDefinition,
    WorkflowDetail,
    WorkflowRun,
    WorkflowRunDetail,
    WorkflowStepDef,
  } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { router } from '$lib/router.svelte';
  import WorkflowCanvas from './WorkflowCanvas.svelte';
  import WorkflowInspector from './WorkflowInspector.svelte';
  import WorkflowRunsPane from './WorkflowRunsPane.svelte';
  import WorkflowSettingsPane from './WorkflowSettingsPane.svelte';
  import {
    TERMINAL_EDGE,
    nextUniqueStepId,
    tidyWorkflowLayout,
    validateWorkflowGraph,
    type StepCatalogItem,
  } from './workflowGraph';

  interface Props {
    workflowId: string;
  }

  let { workflowId }: Props = $props();

  let activeTab = $state<'editor' | 'runs' | 'settings'>('editor');
  let detail = $state<WorkflowDetail | null>(null);
  let draft = $state<WorkflowDefinition | null>(null);
  let runs = $state<WorkflowRun[]>([]);
  let selectedRun = $state<WorkflowRunDetail | null>(null);
  let loading = $state(true);
  let loadingRun = $state(false);
  let replayingId = $state<string | null>(null);
  let saving = $state(false);
  let publishing = $state(false);
  let toggling = $state(false);
  let errorMessage = $state('');

  let selectedTarget = $state<string | null>(null);
  let catalogOpen = $state(false);
  let pendingInsert = $state<{ afterStepId: string | null; edgeKind: 'start' | 'next' | 'on_true' | 'on_false' } | null>(null);
  let zoom = $state(0.9);

  let undoStack = $state<string[]>([]);
  let redoStack = $state<string[]>([]);
  let dirty = $state(false);

  const readOnly = $derived(Boolean(detail?.workflow.read_only));
  const liveIssues = $derived(draft ? validateWorkflowGraph(draft) : detail?.issues ?? []);

  function clonePlain<T>(value: T): T {
    return JSON.parse(JSON.stringify(value));
  }

  async function loadDetail() {
    loading = true;
    errorMessage = '';
    try {
      const [detRes, runsRes] = await Promise.all([
        api.get<ApiResponse<WorkflowDetail>>(`/api/v1/admin/workflows/${encodeURIComponent(workflowId)}`),
        api.get<ApiResponse<{ runs: WorkflowRun[] }>>(`/api/v1/admin/workflows/runs?workflow_id=${encodeURIComponent(workflowId)}&limit=30`),
      ]);
      detail = detRes.data;
      draft = clonePlain(detRes.data.draft);
      runs = Array.isArray(runsRes?.data?.runs) ? runsRes.data.runs : [];
      undoStack = [];
      redoStack = [];
      dirty = false;
      if (runs.length > 0 && !selectedRun) {
        void selectRun(runs[0]);
      }
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorLoad');
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void loadDetail();
  });

  function pushSnapshot() {
    if (!draft) return;
    undoStack = [...undoStack.slice(-24), JSON.stringify(draft)];
    redoStack = [];
    dirty = true;
  }

  function mutateDraft(fn: (d: WorkflowDefinition) => WorkflowDefinition) {
    if (!draft || readOnly) return;
    pushSnapshot();
    draft = fn(clonePlain(draft));
  }

  function undo() {
    if (undoStack.length === 0 || !draft) return;
    const prev = undoStack[undoStack.length - 1];
    undoStack = undoStack.slice(0, -1);
    redoStack = [...redoStack, JSON.stringify(draft)];
    draft = JSON.parse(prev);
    dirty = true;
  }

  function redo() {
    if (redoStack.length === 0 || !draft) return;
    const next = redoStack[redoStack.length - 1];
    redoStack = redoStack.slice(0, -1);
    undoStack = [...undoStack, JSON.stringify(draft)];
    draft = JSON.parse(next);
    dirty = true;
  }

  async function saveDraft(): Promise<boolean> {
    if (!draft || !detail || readOnly) return false;
    saving = true;
    errorMessage = '';
    try {
      const res = await api.put<ApiResponse<WorkflowDetail>>(
        `/api/v1/admin/workflows/${encodeURIComponent(draft.id)}`,
        { expected_version: detail.workflow.draft_version ?? 0, draft },
      );
      detail = res.data;
      draft = clonePlain(res.data.draft);
      dirty = false;
      return true;
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorAction');
      return false;
    } finally {
      saving = false;
    }
  }

  async function publishChanges() {
    if (!draft || !detail || readOnly || liveIssues.length > 0) return;
    if (dirty) {
      const ok = await saveDraft();
      if (!ok) return;
    }
    publishing = true;
    errorMessage = '';
    try {
      const res = await api.post<ApiResponse<WorkflowDetail>>(
        `/api/v1/admin/workflows/${encodeURIComponent(draft.id)}/publish`,
        { expected_version: detail.workflow.draft_version ?? 0 },
      );
      detail = res.data;
      draft = clonePlain(res.data.draft);
      dirty = false;
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorAction');
    } finally {
      publishing = false;
    }
  }

  async function toggleLive() {
    if (!detail || readOnly) return;
    const enabling = !detail.workflow.enabled;
    const name = detail.workflow.name || detail.workflow.id;
    const ok = await confirmAction({
      title: enabling ? t('workflows.confirm.enableTitle') : t('workflows.confirm.disableTitle'),
      description: enabling
        ? t('workflows.confirm.enableDesc', { name })
        : t('workflows.confirm.disableDesc', { name }),
      confirmLabel: enabling ? t('members.enable') : t('members.disable'),
      cancelLabel: t('common.cancel'),
      variant: enabling ? 'primary' : 'destructive',
    });
    if (!ok) return;
    toggling = true;
    errorMessage = '';
    try {
      const res = await api.post<ApiResponse<WorkflowDetail>>(
        `/api/v1/admin/workflows/${encodeURIComponent(detail.workflow.id)}/toggle`,
        { enabled: enabling },
      );
      detail = res.data;
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorAction');
    } finally {
      toggling = false;
    }
  }

  async function testRunDraft() {
    if (!draft || liveIssues.length > 0) return;
    if (dirty && !readOnly) {
      const ok = await saveDraft();
      if (!ok) return;
    }
    errorMessage = '';
    try {
      const res = await api.post<ApiResponse<{ run: WorkflowRun }>>(
        `/api/v1/admin/workflows/${encodeURIComponent(draft.id)}/trigger`,
        { use_draft: true, payload: { amount: 25000, company: 'Acme Corp', email: 'lead@example.com' } },
      );
      const runsRes = await api.get<ApiResponse<{ runs: WorkflowRun[] }>>(
        `/api/v1/admin/workflows/runs?workflow_id=${encodeURIComponent(draft.id)}&limit=30`,
      );
      runs = Array.isArray(runsRes?.data?.runs) ? runsRes.data.runs : runs;
      activeTab = 'runs';
      if (res?.data?.run) {
        await selectRun(res.data.run);
      }
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorAction');
    }
  }

  async function selectRun(run: WorkflowRun) {
    loadingRun = true;
    try {
      const res = await api.get<ApiResponse<WorkflowRunDetail>>(`/api/v1/admin/workflows/runs/${encodeURIComponent(run.id)}`);
      selectedRun = res.data;
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorLoad');
    } finally {
      loadingRun = false;
    }
  }

  async function replayRun(run: WorkflowRun) {
    replayingId = run.id;
    try {
      await api.post(`/api/v1/admin/workflows/runs/${encodeURIComponent(run.id)}/replay`, {});
      await selectRun(run);
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorAction');
    } finally {
      replayingId = null;
    }
  }

  async function restoreVersion(version: number) {
    if (!detail || readOnly) return;
    const ok = await confirmAction({
      title: t('workflows.restoreVersion'),
      description: `v${version}`,
      confirmLabel: t('workflows.restoreVersion'),
      cancelLabel: t('common.cancel'),
    });
    if (!ok) return;
    try {
      const res = await api.post<ApiResponse<WorkflowDetail>>(
        `/api/v1/admin/workflows/${encodeURIComponent(detail.workflow.id)}/versions/${version}/restore`,
        {},
      );
      detail = res.data;
      draft = clonePlain(res.data.draft);
      dirty = false;
      router.setDirty(false);
      activeTab = 'editor';
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorAction');
    }
  }

  async function deleteWorkflow() {
    if (!detail || readOnly) return;
    const name = detail.workflow.name || detail.workflow.id;
    const ok = await confirmAction({
      title: t('workflows.confirm.deleteTitle'),
      description: t('workflows.confirm.deleteDesc', { name }),
      confirmLabel: t('common.delete'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    try {
      await api.delete(`/api/v1/admin/workflows/${encodeURIComponent(detail.workflow.id)}`);
      router.navigate('/workflows');
    } catch (err: any) {
      errorMessage = err?.message || t('workflows.errorAction');
    }
  }

  function handlePickCatalog(item: StepCatalogItem) {
    if (!draft || readOnly) return;
    const newId = nextUniqueStepId(draft.steps, item.action);
    const ins = pendingInsert;
    mutateDraft((d) => {
      const anchor = ins?.afterStepId
        ? d.steps.find((s) => s.id === ins.afterStepId)
        : d.steps.find((s) => s.id === selectedTarget) ?? d.steps[d.steps.length - 1];
      const baseX = (anchor?.ui?.x ?? 64) + 320;
      const baseY = anchor?.ui?.y ?? 240;
      const created: WorkflowStepDef = {
        id: newId,
        action: item.action,
        ...clonePlain(item.defaults),
        ui: { x: baseX, y: baseY },
      };

      if (ins?.edgeKind === 'start') {
        created.next = d.steps[0]?.id;
        d.steps = [created, ...d.steps];
      } else if (anchor) {
        if (ins?.edgeKind === 'on_true') {
          created.next = anchor.on_true && anchor.on_true !== TERMINAL_EDGE ? anchor.on_true : undefined;
          anchor.on_true = newId;
        } else if (ins?.edgeKind === 'on_false') {
          created.next = anchor.on_false && anchor.on_false !== TERMINAL_EDGE ? anchor.on_false : undefined;
          anchor.on_false = newId;
        } else {
          created.next = anchor.next && anchor.next !== TERMINAL_EDGE ? anchor.next : undefined;
          anchor.next = newId;
        }
        d.steps = [...d.steps, created];
      } else {
        d.steps = [created];
      }
      if (created.action === 'if_else' && !created.on_true && !created.on_false) {
        created.on_true = created.next || TERMINAL_EDGE;
        created.on_false = TERMINAL_EDGE;
        delete created.next;
      }
      return d;
    });
    pendingInsert = null;
    catalogOpen = false;
    selectedTarget = newId;
  }

  function handleMoveStep(stepId: string, x: number, y: number) {
    if (!draft || readOnly) return;
    draft = {
      ...draft,
      steps: draft.steps.map((s) => (s.id === stepId ? { ...s, ui: { x, y } } : s)),
    };
    dirty = true;
  }

  function handleDeleteStep(stepId: string) {
    if (!draft || readOnly || draft.steps.length <= 1) return;
    mutateDraft((d) => {
      const removed = d.steps.find((s) => s.id === stepId);
      const fallback = removed?.next ?? '';
      d.steps = d.steps
        .filter((s) => s.id !== stepId)
        .map((s) => ({
          ...s,
          next: s.next === stepId ? fallback : s.next,
          on_true: s.on_true === stepId ? (fallback || TERMINAL_EDGE) : s.on_true,
          on_false: s.on_false === stepId ? (fallback || TERMINAL_EDGE) : s.on_false,
        }));
      return d;
    });
    selectedTarget = null;
  }

  function handleKeydown(e: KeyboardEvent) {
    const tag = (e.target as HTMLElement)?.tagName?.toLowerCase();
    if (tag === 'input' || tag === 'textarea' || tag === 'select') return;
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'z') {
      e.preventDefault();
      if (e.shiftKey) redo();
      else undo();
      return;
    }
    if (e.key.toLowerCase() === 'b' && activeTab === 'editor' && !readOnly) {
      e.preventDefault();
      pendingInsert = null;
      catalogOpen = true;
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if loading}
  <div class="py-16 flex justify-center"><PageSpinner /></div>
{:else if !detail || !draft}
  <div class="rounded-xl border border-destructive/30 bg-destructive/10 p-4 text-sm text-destructive">
    {errorMessage || t('workflows.errorLoad')}
  </div>
{:else}
  <div class="space-y-4">
    <!-- Top Header & Subtabs -->
    <div class="flex flex-col gap-3 border-b border-border pb-3 lg:flex-row lg:items-center lg:justify-between">
      <div class="space-y-1">
        <div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <button
            type="button"
            onclick={() => router.navigate('/workflows')}
            class="hover:text-foreground transition-colors"
          >
            ← {t('workflows.backToList')}
          </button>
          <span>/</span>
          <span class="font-semibold text-foreground">{draft.name || draft.id}</span>
          {#if readOnly}
            <Badge variant="outline" size="sm">{t('workflows.readOnlyYaml')}</Badge>
          {:else if detail.workflow.published_version === 0}
            <Badge variant="secondary" size="sm">{t('workflows.draftBanner')}</Badge>
          {:else if dirty || detail.has_unpublished_changes}
            <Badge variant="warning" size="sm">{t('workflows.unpublishedChanges')}</Badge>
          {/if}
          {#if liveIssues.length > 0}
            <button
              type="button"
              onclick={() => {
                activeTab = 'editor';
                catalogOpen = false;
                selectedTarget = liveIssues[0].step_id || 'trigger';
              }}
              class="rounded-md bg-destructive/15 px-2 py-0.5 text-[11px] font-medium text-destructive hover:bg-destructive/25"
            >
              {t('workflows.toFix', { count: liveIssues.length })}
            </button>
          {/if}
        </div>
        <div class="flex items-center gap-1 pt-1">
          {#each ['editor', 'runs', 'settings'] as const as tab}
            <button
              type="button"
              onclick={() => { activeTab = tab; }}
              class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors {activeTab === tab ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:bg-muted/50 hover:text-foreground'}"
            >
              {t(`workflows.${tab}Tab` as any)}{tab === 'runs' && runs.length > 0 ? ` (${runs.length})` : ''}
            </button>
          {/each}
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        {#if !readOnly}
          <Button variant="outline" size="sm" disabled={saving || !dirty} onclick={() => void saveDraft()}>
            {saving ? t('workflows.savingDraft') : t('workflows.saveDraft')}
          </Button>
          <Button
            variant="primary"
            size="sm"
            disabled={publishing || liveIssues.length > 0 || (!dirty && !detail.has_unpublished_changes && (detail.workflow.published_version ?? 0) > 0)}
            onclick={() => void publishChanges()}
          >
            {publishing ? t('workflows.publishing') : t('workflows.publishChanges')}
          </Button>
          <button
            type="button"
            role="switch"
            aria-checked={detail.workflow.enabled}
            disabled={toggling || (detail.workflow.published_version ?? 0) === 0}
            onclick={() => void toggleLive()}
            class="inline-flex h-8 items-center gap-2 rounded-lg border border-border bg-card px-2.5 text-xs font-medium text-foreground disabled:opacity-50"
          >
            <span class="relative inline-flex h-4 w-7 shrink-0 rounded-full transition-colors {detail.workflow.enabled ? 'bg-emerald-500' : 'bg-muted'}">
              <span class="inline-block size-3 translate-y-0.5 rounded-full bg-white transition-transform {detail.workflow.enabled ? 'translate-x-3.5' : 'translate-x-0.5'}"></span>
            </span>
            <span>{t('workflows.liveLabel')}</span>
          </button>
        {/if}
      </div>
    </div>

    {#if errorMessage}
      <div role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-3.5 py-2 text-xs text-destructive">
        {errorMessage}
      </div>
    {/if}

    {#if activeTab === 'editor'}
      <div class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
        <WorkflowCanvas
          trigger={draft.trigger}
          steps={draft.steps}
          issues={liveIssues}
          {selectedTarget}
          {readOnly}
          {zoom}
          canUndo={undoStack.length > 0}
          canRedo={redoStack.length > 0}
          onselect={(target) => {
            selectedTarget = target;
            if (target !== null) catalogOpen = false;
          }}
          onmovestep={handleMoveStep}
          oninsertstep={(afterStepId, edgeKind) => {
            pendingInsert = { afterStepId, edgeKind };
            catalogOpen = true;
          }}
          onaddblock={() => {
            pendingInsert = null;
            catalogOpen = true;
          }}
          ontidy={() => mutateDraft((d) => ({ ...d, steps: tidyWorkflowLayout(d.steps) }))}
          ontestrun={() => void testRunDraft()}
          onundo={undo}
          onredo={redo}
          onzoomchange={(z) => { zoom = z; }}
        />

        <WorkflowInspector
          {draft}
          issues={liveIssues}
          {selectedTarget}
          {catalogOpen}
          {readOnly}
          onselect={(target) => {
            selectedTarget = target;
            catalogOpen = false;
          }}
          onclosecatalog={() => {
            catalogOpen = false;
            pendingInsert = null;
          }}
          onopencatalog={() => {
            pendingInsert = null;
            catalogOpen = true;
          }}
          onupdatetrigger={(trig) => mutateDraft((d) => ({ ...d, trigger: trig }))}
          onupdatestep={(stepId, patch) =>
            mutateDraft((d) => ({
              ...d,
              steps: d.steps.map((s) => (s.id === stepId ? { ...s, ...patch } : s)),
            }))
          }
          ondeletestep={handleDeleteStep}
          onpickcatalog={handlePickCatalog}
        />
      </div>
    {:else if activeTab === 'runs'}
      <WorkflowRunsPane
        trigger={draft.trigger}
        steps={draft.steps}
        {runs}
        {selectedRun}
        {loadingRun}
        {replayingId}
        onselectrun={(r) => void selectRun(r)}
        onrunnow={() => void testRunDraft()}
        onreplay={(r) => void replayRun(r)}
      />
    {:else}
      <WorkflowSettingsPane
        {draft}
        versions={detail.versions}
        yamlText={detail.yaml}
        {readOnly}
        onchangemeta={(patch) => mutateDraft((d) => ({ ...d, ...patch }))}
        onrestoreversion={(v) => void restoreVersion(v)}
        ondeleteworkflow={() => void deleteWorkflow()}
      />
    {/if}
  </div>
{/if}
