<script lang="ts">
  import type {
    WorkflowStepDef,
    WorkflowStepExecution,
    WorkflowTrigger,
    WorkflowValidationIssue,
  } from '$lib/api/types';
  import { i18n, t } from '$lib/i18n/index.svelte';
  import {
    NODE_HEIGHT,
    NODE_WIDTH,
    TRIGGER_X,
    TRIGGER_Y,
    computeCanvasEdges,
    getActionMeta,
    stepSummary,
    stepTitle,
    triggerSummary,
    type CanvasEdge,
  } from './workflowGraph';

  interface Props {
    trigger: WorkflowTrigger;
    steps: WorkflowStepDef[];
    issues?: WorkflowValidationIssue[];
    selectedTarget?: string | null; // 'trigger' | step.id | null
    readOnly?: boolean;
    stepExecutions?: WorkflowStepExecution[];
    zoom?: number;
    canUndo?: boolean;
    canRedo?: boolean;
    onselect?: (target: string | null) => void;
    onmovestep?: (stepId: string, x: number, y: number) => void;
    oninsertstep?: (afterStepId: string | null, edgeKind: 'start' | 'next' | 'on_true' | 'on_false') => void;
    onaddblock?: () => void;
    ontidy?: () => void;
    ontestrun?: () => void;
    onundo?: () => void;
    onredo?: () => void;
    onzoomchange?: (next: number) => void;
  }

  let {
    trigger,
    steps,
    issues = [],
    selectedTarget = null,
    readOnly = false,
    stepExecutions = [],
    zoom = 1,
    canUndo = false,
    canRedo = false,
    onselect,
    onmovestep,
    oninsertstep,
    onaddblock,
    ontidy,
    ontestrun,
    onundo,
    onredo,
    onzoomchange,
  }: Props = $props();

  let panMode = $state(false);
  let panX = $state(0);
  let panY = $state(0);

  let dragState = $state<{
    kind: 'pan' | 'node';
    stepId?: string;
    startClientX: number;
    startClientY: number;
    origX: number;
    origY: number;
    moved: boolean;
  } | null>(null);

  const edges = $derived(computeCanvasEdges(steps));

  const issuesByStep = $derived.by(() => {
    const map = new Map<string, WorkflowValidationIssue[]>();
    for (const iss of issues) {
      const key = iss.step_id || 'trigger';
      const arr = map.get(key) ?? [];
      arr.push(iss);
      map.set(key, arr);
    }
    return map;
  });

  const executionByStep = $derived.by(() => {
    const map = new Map<string, WorkflowStepExecution>();
    for (const ex of stepExecutions) {
      map.set(ex.step_id, ex);
    }
    return map;
  });

  const canvasBounds = $derived.by(() => {
    let maxX = 1180;
    let maxY = 580;
    for (const s of steps) {
      const sx = s.ui?.x ?? TRIGGER_X;
      const sy = s.ui?.y ?? TRIGGER_Y + 150;
      if (sx + NODE_WIDTH + 180 > maxX) maxX = sx + NODE_WIDTH + 180;
      if (sy + NODE_HEIGHT + 160 > maxY) maxY = sy + NODE_HEIGHT + 160;
    }
    return { w: maxX, h: maxY };
  });

  function stepStatusRing(stepId: string): string {
    const ex = executionByStep.get(stepId);
    if (ex) {
      switch (ex.status) {
        case 'completed':
          return 'border-emerald-500/70 ring-1 ring-emerald-500/30';
        case 'failed':
          return 'border-destructive ring-2 ring-destructive/40';
        case 'waiting':
        case 'waiting_approval':
          return 'border-amber-500 ring-2 ring-amber-500/35';
        case 'skipped':
          return 'border-border/70 opacity-70';
      }
    }
    if (selectedTarget === stepId) {
      return 'border-primary ring-2 ring-primary/35 shadow-md';
    }
    if ((issuesByStep.get(stepId)?.length ?? 0) > 0) {
      return 'border-destructive/70 ring-1 ring-destructive/25';
    }
    return 'border-border hover:border-foreground/30';
  }

  function handleCanvasMouseDown(e: MouseEvent) {
    if (e.button !== 0) return;
    if ((e.target as HTMLElement)?.closest('[data-node-card], [data-edge-insert], [data-canvas-dock]')) {
      return;
    }
    dragState = {
      kind: 'pan',
      startClientX: e.clientX,
      startClientY: e.clientY,
      origX: panX,
      origY: panY,
      moved: false,
    };
  }

  function handleNodeMouseDown(e: MouseEvent, step: WorkflowStepDef) {
    if (e.button !== 0 || readOnly || panMode) return;
    e.stopPropagation();
    dragState = {
      kind: 'node',
      stepId: step.id,
      startClientX: e.clientX,
      startClientY: e.clientY,
      origX: step.ui?.x ?? TRIGGER_X,
      origY: step.ui?.y ?? TRIGGER_Y + 150,
      moved: false,
    };
  }

  function handleWindowMouseMove(e: MouseEvent) {
    if (!dragState) return;
    const dx = e.clientX - dragState.startClientX;
    const dy = e.clientY - dragState.startClientY;
    if (Math.abs(dx) > 3 || Math.abs(dy) > 3) {
      dragState.moved = true;
    }
    if (dragState.kind === 'pan') {
      panX = dragState.origX + dx;
      panY = dragState.origY + dy;
    } else if (dragState.kind === 'node' && dragState.stepId) {
      const nextX = Math.max(24, Math.round((dragState.origX + dx / zoom) / 8) * 8);
      const nextY = Math.max(24, Math.round((dragState.origY + dy / zoom) / 8) * 8);
      onmovestep?.(dragState.stepId, nextX, nextY);
    }
  }

  function handleWindowMouseUp() {
    if (dragState && dragState.kind === 'pan' && !dragState.moved) {
      onselect?.(null);
    }
    dragState = null;
  }

  function edgeStrokeClass(edge: CanvasEdge): string {
    if (edge.edgeKind === 'on_true') return 'stroke-emerald-500/70';
    if (edge.edgeKind === 'on_false') return 'stroke-muted-foreground/60';
    return 'stroke-muted-foreground/45';
  }
</script>

<svelte:window onmousemove={handleWindowMouseMove} onmouseup={handleWindowMouseUp} />

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
  role="application"
  aria-label={t('workflows.editorTab')}
  onmousedown={handleCanvasMouseDown}
  class="workflow-canvas-surface relative w-full overflow-hidden rounded-xl border border-border bg-muted/20 select-none {panMode ? 'cursor-grab active:cursor-grabbing' : 'cursor-default'} {readOnly ? 'h-[480px]' : 'h-[560px]'}"
>
  <div
    class="absolute inset-0 origin-top-left"
    style="transform: translate({panX}px, {panY}px) scale({zoom}); width: {canvasBounds.w}px; height: {canvasBounds.h}px;"
  >
    <!-- Orthogonal Connectors -->
    <svg
      class="pointer-events-none absolute inset-0 overflow-visible"
      width={canvasBounds.w}
      height={canvasBounds.h}
    >
      {#each edges as edge (edge.id)}
        <path
          d={edge.path}
          fill="none"
          stroke-width="1.75"
          class={edgeStrokeClass(edge)}
        />
        {#if edge.label}
          <g transform="translate({edge.labelX}, {edge.labelY})">
            <rect
              x="-16"
              y="-10"
              width="32"
              height="18"
              rx="6"
              class="fill-background stroke-border"
              stroke-width="1"
            />
            <text
              x="0"
              y="3"
              text-anchor="middle"
              class="text-[10px] font-medium {edge.edgeKind === 'on_true' ? 'fill-emerald-500' : 'fill-muted-foreground'}"
            >
              {edge.edgeKind === 'on_true' ? t('workflows.branchYes') : t('workflows.branchNo')}
            </text>
          </g>
        {/if}
      {/each}
    </svg>

    {#if !readOnly}
      {#each edges as edge (edge.id)}
        <button
          type="button"
          data-edge-insert
          title={t('workflows.addBlock')}
          onclick={(e) => {
            e.stopPropagation();
            oninsertstep?.(edge.fromStepId ?? null, edge.edgeKind);
          }}
          style="left: {edge.midX - 11}px; top: {edge.midY - 11}px;"
          class="absolute z-10 flex size-[22px] items-center justify-center rounded-full border border-border bg-card text-xs font-medium text-muted-foreground shadow-xs transition-all hover:scale-110 hover:border-primary hover:text-foreground"
        >
          +
        </button>
      {/each}
    {/if}

    <!-- Trigger Card -->
    <button
      type="button"
      data-node-card="trigger"
      onclick={(e) => {
        e.stopPropagation();
        onselect?.('trigger');
      }}
      style="left: {TRIGGER_X}px; top: {TRIGGER_Y}px; width: {NODE_WIDTH}px; height: {NODE_HEIGHT}px;"
      class="absolute z-10 flex flex-col justify-between rounded-xl border bg-card p-3 text-left shadow-xs transition-all {selectedTarget === 'trigger' ? 'border-primary ring-2 ring-primary/35 shadow-md' : (issuesByStep.get('trigger')?.length ?? 0) > 0 ? 'border-destructive/70 ring-1 ring-destructive/25' : 'border-border hover:border-foreground/30'}"
    >
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs font-semibold text-foreground">{t('workflows.triggerNodeTitle')}</span>
        <span class="inline-flex items-center gap-1 rounded-md border border-border bg-muted/60 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
          <svg class="size-3 text-amber-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"></polygon></svg>
          {t('workflows.triggerBadge')}
        </span>
      </div>
      <div class="truncate text-xs text-muted-foreground">
        {triggerSummary(trigger)}
      </div>
    </button>

    <!-- Step Nodes -->
    {#each steps as step, idx (step.id)}
      {@const sx = step.ui?.x ?? TRIGGER_X + idx * 320}
      {@const sy = step.ui?.y ?? TRIGGER_Y + 152}
      {@const meta = getActionMeta(step.action)}
      {@const nodeIssues = issuesByStep.get(step.id) ?? []}
      {@const exec = executionByStep.get(step.id)}
      <button
        type="button"
        data-node-card={step.id}
        onmousedown={(e) => handleNodeMouseDown(e, step)}
        onclick={(e) => {
          e.stopPropagation();
          onselect?.(step.id);
        }}
        style="left: {sx}px; top: {sy}px; width: {NODE_WIDTH}px; height: {NODE_HEIGHT}px;"
        class="absolute z-10 flex flex-col justify-between rounded-xl border bg-card p-3 text-left shadow-xs transition-all {stepStatusRing(step.id)}"
      >
        <div class="flex items-center justify-between gap-2">
          <div class="flex min-w-0 items-center gap-2">
            <span class="inline-flex size-5 shrink-0 items-center justify-center rounded border text-[9px] font-bold {meta.accentClass}">
              {meta.badgeText}
            </span>
            <span class="truncate text-xs font-semibold text-foreground">{stepTitle(step, i18n.locale)}</span>
          </div>
          {#if exec}
            <span class="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium {exec.status === 'completed' ? 'bg-emerald-500/15 text-emerald-500' : exec.status === 'failed' ? 'bg-destructive/15 text-destructive' : exec.status === 'skipped' ? 'bg-muted text-muted-foreground' : 'bg-amber-500/15 text-amber-500'}">
              {t(`workflows.status.${exec.status}` as any)}
            </span>
          {:else if nodeIssues.length > 0}
            <span
              class="inline-flex size-5 shrink-0 items-center justify-center rounded-md bg-destructive/15 text-destructive"
              title={nodeIssues[0].message}
            >
              <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"></path><path d="M12 9v4"></path><path d="M12 17h.01"></path></svg>
            </span>
          {/if}
        </div>
        <div class="truncate text-[11px] font-mono text-muted-foreground">
          {stepSummary(step)}
        </div>
      </button>
    {/each}
  </div>

  <!-- Floating Bottom Toolbar -->
  <div
    data-canvas-dock
    class="absolute bottom-3 left-1/2 z-20 flex max-w-[calc(100%-1.5rem)] -translate-x-1/2 items-center gap-1 overflow-x-auto whitespace-nowrap rounded-xl border border-border bg-card/95 px-2 py-1.5 shadow-lg backdrop-blur-sm"
  >
    {#if !readOnly}
      <button
        type="button"
        onclick={() => { panMode = false; }}
        title={t('workflows.selectMode')}
        class="rounded-md px-2 py-1 text-xs font-medium transition-colors {!panMode ? 'bg-muted text-foreground' : 'text-muted-foreground hover:text-foreground'}"
      >
        {t('workflows.selectMode')}
      </button>
      <button
        type="button"
        onclick={() => { panMode = true; }}
        title={t('workflows.handMode')}
        class="rounded-md px-2 py-1 text-xs font-medium transition-colors {panMode ? 'bg-muted text-foreground' : 'text-muted-foreground hover:text-foreground'}"
      >
        {t('workflows.handMode')}
      </button>
      <span class="mx-1 h-4 w-px bg-border"></span>
      <button
        type="button"
        onclick={() => onaddblock?.()}
        class="inline-flex items-center gap-1.5 rounded-md bg-primary/15 px-2.5 py-1 text-xs font-medium text-primary transition-colors hover:bg-primary/25"
      >
        <span>+ {t('workflows.addBlock')}</span>
        <kbd class="rounded border border-primary/30 px-1 text-[10px] font-mono">B</kbd>
      </button>
      <button
        type="button"
        onclick={() => ontidy?.()}
        class="rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
      >
        {t('workflows.tidyUp')}
      </button>
      <button
        type="button"
        onclick={() => ontestrun?.()}
        class="rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
      >
        {t('workflows.testRun')}
      </button>
      <span class="mx-1 h-4 w-px bg-border"></span>
      <button
        type="button"
        disabled={!canUndo}
        onclick={() => onundo?.()}
        title={t('workflows.undo')}
        class="rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-40"
      >
        ↶
      </button>
      <button
        type="button"
        disabled={!canRedo}
        onclick={() => onredo?.()}
        title={t('workflows.redo')}
        class="rounded-md px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-40"
      >
        ↷
      </button>
      <span class="mx-1 h-4 w-px bg-border"></span>
    {/if}
    <select
      aria-label="Zoom"
      value={String(Math.round(zoom * 100))}
      onchange={(e) => {
        const pct = Number((e.currentTarget as HTMLSelectElement).value);
        if (pct > 0) onzoomchange?.(pct / 100);
      }}
      class="h-7 rounded-md border border-border bg-background px-1.5 text-xs text-foreground"
    >
      <option value="75">75%</option>
      <option value="85">85%</option>
      <option value="90">90%</option>
      <option value="100">100%</option>
      <option value="125">125%</option>
    </select>
  </div>
</div>

<style>
  .workflow-canvas-surface {
    background-image: radial-gradient(color-mix(in srgb, var(--border) 85%, transparent) 1px, transparent 1px);
    background-size: 18px 18px;
  }
</style>
