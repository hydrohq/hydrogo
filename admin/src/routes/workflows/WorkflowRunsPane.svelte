<script lang="ts">
  import type { WorkflowRun, WorkflowRunDetail, WorkflowStepDef, WorkflowTrigger } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import WorkflowCanvas from './WorkflowCanvas.svelte';

  interface Props {
    trigger: WorkflowTrigger;
    steps: WorkflowStepDef[];
    runs: WorkflowRun[];
    selectedRun: WorkflowRunDetail | null;
    loadingRun?: boolean;
    replayingId?: string | null;
    onselectrun?: (run: WorkflowRun) => void;
    onrunnow?: () => void;
    onreplay?: (run: WorkflowRun) => void;
  }

  let {
    trigger,
    steps,
    runs,
    selectedRun,
    loadingRun = false,
    replayingId = null,
    onselectrun,
    onrunnow,
    onreplay,
  }: Props = $props();

  let zoom = $state(0.75);

  function statusVariant(status: string): 'success' | 'danger' | 'warning' | 'info' | 'secondary' {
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
      default:
        return 'secondary';
    }
  }

  function formatTs(iso?: string | null): string {
    if (!iso) return '-';
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
  }
</script>

<div class="grid gap-4 lg:grid-cols-[260px_1fr_300px]">
  <!-- Left: Run History List -->
  <div class="flex min-w-0 flex-col rounded-xl border border-border bg-card overflow-hidden">
    <div class="flex items-center justify-between border-b border-border px-3 py-2.5">
      <span class="text-xs font-semibold uppercase tracking-wider text-muted-foreground">{t('workflows.runsTab')}</span>
      <Button variant="outline" size="sm" onclick={() => onrunnow?.()}>
        <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="6 3 20 12 6 21 6 3"></polygon></svg>
        <span>{t('workflows.runNow')}</span>
      </Button>
    </div>
    <div class="max-h-[430px] divide-y divide-border/60 overflow-y-auto">
      {#if runs.length === 0}
        <p class="p-4 text-xs text-muted-foreground">{t('workflows.emptyRuns')}</p>
      {:else}
        {#each runs as r (r.id)}
          {@const active = selectedRun?.run.id === r.id}
          <button
            type="button"
            onclick={() => onselectrun?.(r)}
            class="w-full px-3 py-2.5 text-left transition-colors {active ? 'bg-accent/70' : 'hover:bg-muted/40'}"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="truncate font-mono text-[11px] font-medium text-foreground">{r.id}</span>
              <Badge variant={statusVariant(r.status)} size="sm">{t(`workflows.status.${r.status}` as any)}</Badge>
            </div>
            <div class="mt-1 flex items-center justify-between text-[11px] text-muted-foreground">
              <span>{r.trigger_topic || t('workflows.trigger.manual')}</span>
              <span>{formatTs(r.updated_at)}</span>
            </div>
          </button>
        {/each}
      {/if}
    </div>
  </div>

  <!-- Center: Read-Only Graph Overlay -->
  <div class="min-w-0">
    <WorkflowCanvas
      {trigger}
      {steps}
      readOnly={true}
      stepExecutions={selectedRun?.steps ?? []}
      {zoom}
      onzoomchange={(z) => { zoom = z; }}
    />
  </div>

  <!-- Right: Step Execution Summary & Logs -->
  <div class="flex min-w-0 flex-col rounded-xl border border-border bg-card overflow-hidden">
    <div class="flex items-center justify-between border-b border-border px-3 py-2.5">
      <span class="text-xs font-semibold uppercase tracking-wider text-muted-foreground">{t('workflows.stepsTimeline')}</span>
      {#if selectedRun?.run.status === 'failed'}
        <Button
          variant="outline"
          size="sm"
          disabled={replayingId === selectedRun.run.id}
          onclick={() => selectedRun && onreplay?.(selectedRun.run)}
        >
          {replayingId === selectedRun.run.id ? t('workflows.replaying') : t('workflows.replay')}
        </Button>
      {/if}
    </div>
    <div class="max-h-[430px] overflow-y-auto p-3 space-y-2.5">
      {#if loadingRun}
        <p class="text-xs text-muted-foreground">...</p>
      {:else if !selectedRun}
        <p class="text-xs text-muted-foreground">{t('workflows.selectRunHint')}</p>
      {:else}
        {#if selectedRun.run.last_error}
          <div class="rounded-lg border border-destructive/30 bg-destructive/10 p-2 text-xs font-mono text-destructive">
            {selectedRun.run.last_error}
          </div>
        {/if}
        {#each selectedRun.steps as st (st.id)}
          <div class="rounded-lg border border-border bg-background/60 p-2.5 space-y-1">
            <div class="flex items-center justify-between gap-2">
              <span class="font-mono text-xs font-medium text-foreground">{st.step_id}</span>
              <Badge variant={statusVariant(st.status)} size="sm">{t(`workflows.status.${st.status}` as any)}</Badge>
            </div>
            <div class="text-[11px] text-muted-foreground">{st.action} · {t('workflows.attempt', { attempt: st.attempt })}</div>
            {#if st.last_error}
              <div class="text-[11px] font-mono text-destructive">{st.last_error}</div>
            {/if}
            {#if st.output_json && st.output_json !== '{}'}
              <pre class="overflow-x-auto rounded border border-border/60 bg-muted/40 p-1.5 text-[10px] font-mono text-foreground">{st.output_json}</pre>
            {/if}
          </div>
        {/each}
      {/if}
    </div>
  </div>
</div>
