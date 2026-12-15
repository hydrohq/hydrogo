<script lang="ts">
  import type {
    WorkflowDefinition,
    WorkflowStepDef,
    WorkflowTrigger,
    WorkflowValidationIssue,
  } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import { i18n, t } from '$lib/i18n/index.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import {
    STEP_CATALOG,
    TERMINAL_EDGE,
    getActionMeta,
    stepTitle,
    type StepCatalogItem,
  } from './workflowGraph';

  interface Props {
    draft: WorkflowDefinition;
    issues: WorkflowValidationIssue[];
    selectedTarget: string | null;
    catalogOpen?: boolean;
    readOnly?: boolean;
    onselect?: (target: string | null) => void;
    onclosecatalog?: () => void;
    onopencatalog?: () => void;
    onupdatetrigger?: (trigger: WorkflowTrigger) => void;
    onupdatestep?: (stepId: string, patch: Partial<WorkflowStepDef>) => void;
    ondeletestep?: (stepId: string) => void;
    onpickcatalog?: (item: StepCatalogItem) => void;
  }

  let {
    draft,
    issues,
    selectedTarget,
    catalogOpen = false,
    readOnly = false,
    onselect,
    onclosecatalog,
    onopencatalog,
    onupdatetrigger,
    onupdatestep,
    ondeletestep,
    onpickcatalog,
  }: Props = $props();

  let catalogSearch = $state('');
  let varPickerOpen = $state(false);
  let varTargetField = $state<'when' | 'to' | 'subject' | 'text' | 'record_id' | 'url' | 'title_template'>('when');

  // Quick condition builder state (synced when editing a step)
  let condField = $state('event.amount');
  let condOp = $state('>=');
  let condVal = $state('500');

  const EVENT_OPTIONS = [
    'content.created',
    'content.updated',
    'content.deleted',
    'order.created',
    'order.paid',
    'order.refunded',
    'member.registered',
    'page.published',
    'news.published',
  ];

  const selectedStep = $derived(
    selectedTarget && selectedTarget !== 'trigger'
      ? draft.steps.find((s) => s.id === selectedTarget) ?? null
      : null,
  );

  const otherSteps = $derived(
    selectedStep ? draft.steps.filter((s) => s.id !== selectedStep.id) : [],
  );

  const filteredCatalog = $derived.by(() => {
    const q = catalogSearch.trim().toLowerCase();
    if (!q) return STEP_CATALOG;
    return STEP_CATALOG.filter(
      (item) =>
        item.label.toLowerCase().includes(q) ||
        item.labelTr.toLowerCase().includes(q) ||
        item.action.toLowerCase().includes(q) ||
        item.description.toLowerCase().includes(q),
    );
  });

  const variableOptions = $derived.by(() => {
    const vars: Array<{ group: string; token: string; expr: string; label: string }> = [
      { group: 'Event', token: '{{event.id}}', expr: 'event.id', label: 'Event › Record ID' },
      { group: 'Event', token: '{{event.status}}', expr: 'event.status', label: 'Event › Status' },
      { group: 'Event', token: '{{event.email}}', expr: 'event.email', label: 'Event › Email' },
      { group: 'Event', token: '{{event.amount}}', expr: 'event.amount', label: 'Event › Amount' },
      { group: 'Event', token: '{{event.company}}', expr: 'event.company', label: 'Event › Company' },
    ];
    for (const col of schema.collections.slice(0, 8)) {
      for (const f of (col.fields || []).slice(0, 6)) {
        vars.push({
          group: col.label || col.id,
          token: `{{event.${f.id}}}`,
          expr: `event.${f.id}`,
          label: `${col.label || col.id} › ${f.label || f.id}`,
        });
      }
    }
    return vars;
  });

  function insertVariable(expr: string, token: string) {
    if (!selectedStep || readOnly) return;
    const isCond = varTargetField === 'when';
    const current = String(selectedStep[varTargetField] ?? '');
    const addition = isCond ? expr : token;
    const nextVal = current ? (isCond ? addition : `${current}${addition}`) : addition;
    onupdatestep?.(selectedStep.id, { [varTargetField]: nextVal });
    varPickerOpen = false;
  }

  function applyQuickCondition() {
    if (!selectedStep || readOnly) return;
    const raw = condVal.trim();
    const needsQuotes = raw !== '' && !/^-?\d+(\.\d+)?$/.test(raw) && raw !== 'true' && raw !== 'false' && !raw.startsWith('"');
    const rhs = needsQuotes ? `"${raw}"` : raw;
    onupdatestep?.(selectedStep.id, { when: `${condField.trim()} ${condOp} ${rhs}` });
  }

  function formatDataJSON(data?: Record<string, unknown>): string {
    try {
      return JSON.stringify(data ?? {}, null, 2);
    } catch {
      return '{}';
    }
  }

  function updateDataJSON(stepId: string, raw: string) {
    try {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        onupdatestep?.(stepId, { data: parsed });
      }
    } catch {
      // Allow user to finish typing valid JSON before syncing object state.
    }
  }
</script>

<aside class="flex h-[560px] flex-col rounded-xl border border-border bg-card overflow-hidden">
  {#if catalogOpen && !readOnly}
    <!-- Mode 3: Step Catalog -->
    <div class="flex items-center gap-2 border-b border-border px-3.5 py-2.5">
      <button
        type="button"
        onclick={() => onclosecatalog?.()}
        class="rounded-md p-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
        aria-label={t('workflows.cancel')}
      >
        ←
      </button>
      <span class="text-xs font-semibold text-foreground">{t('workflows.addStepTitle')}</span>
    </div>
    <div class="border-b border-border/60 p-3">
      <input
        type="text"
        bind:value={catalogSearch}
        placeholder={t('workflows.searchSteps')}
        class="h-8 w-full rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
      />
    </div>
    <div class="flex-1 overflow-y-auto p-3 space-y-4">
      {#each ['logic', 'records', 'messaging', 'approvals', 'integrations'] as const as cat}
        {@const items = filteredCatalog.filter((c) => c.category === cat)}
        {#if items.length > 0}
          <div class="space-y-1.5">
            <div class="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
              {t(`workflows.cat.${cat}` as any)}
            </div>
            {#each items as item (item.action)}
              <button
                type="button"
                onclick={() => {
                  onpickcatalog?.(item);
                  catalogSearch = '';
                }}
                class="flex w-full items-start gap-2.5 rounded-lg border border-border/70 bg-background/60 p-2.5 text-left transition-colors hover:border-primary/50 hover:bg-accent/50"
              >
                <span class="mt-0.5 inline-flex size-5 shrink-0 items-center justify-center rounded border text-[9px] font-bold {item.accentClass}">
                  {item.badgeText}
                </span>
                <div class="min-w-0">
                  <div class="text-xs font-medium text-foreground">
                    {i18n.locale === 'tr' ? item.labelTr : item.label}
                  </div>
                  <div class="text-[11px] text-muted-foreground">
                    {i18n.locale === 'tr' ? item.descriptionTr : item.description}
                  </div>
                </div>
              </button>
            {/each}
          </div>
        {/if}
      {/each}
    </div>
  {:else if selectedTarget === 'trigger'}
    <!-- Mode 2A: Trigger Inspector -->
    <div class="flex items-center justify-between border-b border-border px-3.5 py-2.5">
      <div class="flex items-center gap-2">
        <button
          type="button"
          onclick={() => onselect?.(null)}
          class="rounded-md p-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
          aria-label={t('workflows.backToList')}
        >
          ←
        </button>
        <span class="text-xs font-semibold text-foreground">{t('workflows.triggerNodeTitle')}</span>
      </div>
      <Badge variant="warning" size="sm">{t('workflows.triggerBadge')}</Badge>
    </div>
    <div class="flex-1 overflow-y-auto p-3.5 space-y-4 text-xs">
      <div class="space-y-1.5">
        <label for="wf-trig-event" class="font-medium text-foreground">Event Topic</label>
        <select
          id="wf-trig-event"
          disabled={readOnly}
          value={draft.trigger.event ?? ''}
          onchange={(e) => onupdatetrigger?.({ ...draft.trigger, event: (e.currentTarget as HTMLSelectElement).value || undefined })}
          class="h-8 w-full rounded-md border border-border bg-background px-2 text-xs text-foreground disabled:opacity-60"
        >
          <option value="">None</option>
          {#each EVENT_OPTIONS as ev}
            <option value={ev}>{ev}</option>
          {/each}
        </select>
      </div>
      <div class="space-y-1.5">
        <label for="wf-trig-cron" class="font-medium text-foreground">Cron Schedule</label>
        <input
          id="wf-trig-cron"
          type="text"
          disabled={readOnly}
          placeholder="0 * * * *"
          value={draft.trigger.cron ?? ''}
          oninput={(e) => onupdatetrigger?.({ ...draft.trigger, cron: (e.currentTarget as HTMLInputElement).value || undefined })}
          class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground disabled:opacity-60"
        />
      </div>
      <label class="flex items-center gap-2 rounded-lg border border-border bg-background/50 p-2.5 cursor-pointer">
        <input
          type="checkbox"
          disabled={readOnly}
          checked={Boolean(draft.trigger.manual)}
          onchange={(e) => onupdatetrigger?.({ ...draft.trigger, manual: (e.currentTarget as HTMLInputElement).checked })}
        />
        <span class="font-medium text-foreground">Allow manual &amp; test runs</span>
      </label>
    </div>
  {:else if selectedStep}
    <!-- Mode 2B: Step Node Inspector -->
    {@const meta = getActionMeta(selectedStep.action)}
    {@const nodeIssues = issues.filter((iss) => iss.step_id === selectedStep.id)}
    <div class="flex items-center justify-between border-b border-border px-3.5 py-2.5">
      <div class="flex min-w-0 items-center gap-2">
        <button
          type="button"
          onclick={() => onselect?.(null)}
          class="rounded-md p-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
          aria-label={t('workflows.backToList')}
        >
          ←
        </button>
        <span class="inline-flex size-5 shrink-0 items-center justify-center rounded border text-[9px] font-bold {meta.accentClass}">
          {meta.badgeText}
        </span>
        <span class="truncate text-xs font-semibold text-foreground">{stepTitle(selectedStep, i18n.locale)}</span>
      </div>
      <span class="font-mono text-[10px] text-muted-foreground">{selectedStep.id}</span>
    </div>

    <div class="flex-1 overflow-y-auto p-3.5 space-y-3.5 text-xs">
      {#if nodeIssues.length > 0}
        <div class="rounded-lg border border-destructive/30 bg-destructive/10 p-2.5 space-y-1">
          {#each nodeIssues as iss}
            <div class="text-[11px] font-medium text-destructive">{iss.message}</div>
          {/each}
        </div>
      {/if}

      <div class="space-y-1">
        <label for="wf-step-label" class="font-medium text-foreground">Label</label>
        <input
          id="wf-step-label"
          type="text"
          disabled={readOnly}
          value={selectedStep.label ?? ''}
          placeholder={i18n.locale === 'tr' ? meta.labelTr : meta.label}
          oninput={(e) => onupdatestep?.(selectedStep.id, { label: (e.currentTarget as HTMLInputElement).value })}
          class="h-8 w-full rounded-md border border-border bg-background px-2.5 text-xs text-foreground disabled:opacity-60"
        />
      </div>

      {#if selectedStep.action === 'if_else' || selectedStep.action === 'filter'}
        <div class="space-y-2 rounded-lg border border-border bg-muted/20 p-2.5">
          <div class="flex items-center justify-between">
            <label for="wf-step-when" class="font-medium text-foreground">Condition</label>
            {#if !readOnly}
              <button
                type="button"
                onclick={() => { varTargetField = 'when'; varPickerOpen = !varPickerOpen; }}
                class="rounded border border-border bg-background px-1.5 py-0.5 font-mono text-[10px] text-primary hover:bg-accent"
              >
                {'{ }'} {t('workflows.insertVar')}
              </button>
            {/if}
          </div>
          <input
            id="wf-step-when"
            type="text"
            disabled={readOnly}
            value={selectedStep.when ?? ''}
            placeholder="event.amount >= 500"
            oninput={(e) => onupdatestep?.(selectedStep.id, { when: (e.currentTarget as HTMLInputElement).value })}
            class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground disabled:opacity-60"
          />
          {#if !readOnly}
            <div class="grid grid-cols-[1fr_64px_1fr] gap-1 pt-1">
              <input type="text" bind:value={condField} class="h-7 rounded border border-border bg-background px-1.5 font-mono text-[11px]" />
              <select bind:value={condOp} class="h-7 rounded border border-border bg-background px-1 font-mono text-[11px]">
                <option value="==">==</option>
                <option value="!=">!=</option>
                <option value=">=">&gt;=</option>
                <option value=">">&gt;</option>
                <option value="<=">&lt;=</option>
                <option value="<">&lt;</option>
              </select>
              <input type="text" bind:value={condVal} class="h-7 rounded border border-border bg-background px-1.5 font-mono text-[11px]" />
            </div>
            <Button variant="outline" size="sm" onclick={applyQuickCondition}>Apply rule</Button>
          {/if}
        </div>
      {/if}

      {#if selectedStep.action === 'delay'}
        <div class="space-y-1">
          <label for="wf-step-dur" class="font-medium text-foreground">Duration</label>
          <input
            id="wf-step-dur"
            type="text"
            disabled={readOnly}
            placeholder="15m"
            value={selectedStep.duration ?? ''}
            oninput={(e) => onupdatestep?.(selectedStep.id, { duration: (e.currentTarget as HTMLInputElement).value })}
            class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground"
          />
        </div>
      {/if}

      {#if selectedStep.action === 'mail.send'}
        <div class="space-y-2">
          <div class="space-y-1">
            <div class="flex items-center justify-between">
              <label for="wf-step-to" class="font-medium text-foreground">To</label>
              {#if !readOnly}
                <button
                  type="button"
                  onclick={() => { varTargetField = 'to'; varPickerOpen = !varPickerOpen; }}
                  class="font-mono text-[10px] text-primary hover:underline"
                >
                  {'{ }'} Variable
                </button>
              {/if}
            </div>
            <input
              id="wf-step-to"
              type="text"
              disabled={readOnly}
              value={selectedStep.to ?? ''}
              placeholder={'{{event.email}}'}
              oninput={(e) => onupdatestep?.(selectedStep.id, { to: (e.currentTarget as HTMLInputElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
            />
          </div>
          <div class="space-y-1">
            <div class="flex items-center justify-between">
              <label for="wf-step-subj" class="font-medium text-foreground">Subject</label>
              {#if !readOnly}
                <button
                  type="button"
                  onclick={() => { varTargetField = 'subject'; varPickerOpen = !varPickerOpen; }}
                  class="font-mono text-[10px] text-primary hover:underline"
                >
                  {'{ }'} Variable
                </button>
              {/if}
            </div>
            <input
              id="wf-step-subj"
              type="text"
              disabled={readOnly}
              value={selectedStep.subject ?? ''}
              oninput={(e) => onupdatestep?.(selectedStep.id, { subject: (e.currentTarget as HTMLInputElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
            />
          </div>
          <div class="space-y-1">
            <label for="wf-step-text" class="font-medium text-foreground">Message</label>
            <textarea
              id="wf-step-text"
              rows={3}
              disabled={readOnly}
              value={selectedStep.text ?? ''}
              oninput={(e) => onupdatestep?.(selectedStep.id, { text: (e.currentTarget as HTMLTextAreaElement).value })}
              class="w-full rounded-md border border-border bg-background p-2 text-xs text-foreground"
            ></textarea>
          </div>
        </div>
      {/if}

      {#if selectedStep.action === 'record.create' || selectedStep.action === 'record.update'}
        <div class="space-y-2">
          <div class="space-y-1">
            <label for="wf-step-col" class="font-medium text-foreground">Collection</label>
            <select
              id="wf-step-col"
              disabled={readOnly}
              value={selectedStep.collection ?? ''}
              onchange={(e) => onupdatestep?.(selectedStep.id, { collection: (e.currentTarget as HTMLSelectElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2 text-xs text-foreground"
            >
              <option value="">Select collection...</option>
              {#each schema.collections as col (col.id)}
                <option value={col.id}>{col.label || col.id} ({col.id})</option>
              {/each}
            </select>
          </div>
          {#if selectedStep.action === 'record.update'}
            <div class="space-y-1">
              <label for="wf-step-recid" class="font-medium text-foreground">Record ID</label>
              <input
                id="wf-step-recid"
                type="text"
                disabled={readOnly}
                value={selectedStep.record_id ?? ''}
                oninput={(e) => onupdatestep?.(selectedStep.id, { record_id: (e.currentTarget as HTMLInputElement).value })}
                class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground"
              />
            </div>
          {/if}
          <div class="space-y-1">
            <label for="wf-step-data" class="font-medium text-foreground">Data (JSON)</label>
            <textarea
              id="wf-step-data"
              rows={3}
              disabled={readOnly}
              value={formatDataJSON(selectedStep.data)}
              oninput={(e) => updateDataJSON(selectedStep.id, (e.currentTarget as HTMLTextAreaElement).value)}
              class="w-full rounded-md border border-border bg-background p-2 font-mono text-[11px] text-foreground"
            ></textarea>
          </div>
        </div>
      {/if}

      {#if selectedStep.action === 'http.request' || selectedStep.action === 'http.post' || selectedStep.action === 'http.get'}
        <div class="space-y-2">
          <div class="space-y-1">
            <label for="wf-step-url" class="font-medium text-foreground">URL</label>
            <input
              id="wf-step-url"
              type="text"
              disabled={readOnly}
              value={selectedStep.url ?? ''}
              oninput={(e) => onupdatestep?.(selectedStep.id, { url: (e.currentTarget as HTMLInputElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground"
            />
          </div>
          <div class="space-y-1">
            <label for="wf-step-method" class="font-medium text-foreground">Method</label>
            <select
              id="wf-step-method"
              disabled={readOnly}
              value={selectedStep.method ?? 'POST'}
              onchange={(e) => onupdatestep?.(selectedStep.id, { method: (e.currentTarget as HTMLSelectElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2 text-xs text-foreground"
            >
              <option value="POST">POST</option>
              <option value="GET">GET</option>
              <option value="PUT">PUT</option>
              <option value="PATCH">PATCH</option>
            </select>
          </div>
        </div>
      {/if}

      {#if selectedStep.action === 'approval'}
        <div class="space-y-2">
          <div class="space-y-1">
            <label for="wf-step-apptitle" class="font-medium text-foreground">Approval Title Template</label>
            <input
              id="wf-step-apptitle"
              type="text"
              disabled={readOnly}
              value={selectedStep.title_template ?? ''}
              oninput={(e) => onupdatestep?.(selectedStep.id, { title_template: (e.currentTarget as HTMLInputElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2.5 text-xs text-foreground"
            />
          </div>
          <div class="space-y-1">
            <label for="wf-step-roles" class="font-medium text-foreground">Approver Roles (comma-separated)</label>
            <input
              id="wf-step-roles"
              type="text"
              disabled={readOnly}
              value={(selectedStep.approver_roles ?? []).join(', ')}
              oninput={(e) => onupdatestep?.(selectedStep.id, { approver_roles: (e.currentTarget as HTMLInputElement).value.split(',').map((s) => s.trim()).filter(Boolean) })}
              class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground"
            />
          </div>
        </div>
      {/if}

      {#if selectedStep.action === 'go.handler'}
        <div class="space-y-1">
          <label for="wf-step-handler" class="font-medium text-foreground">Go Handler Name</label>
          <input
            id="wf-step-handler"
            type="text"
            disabled={readOnly}
            value={selectedStep.handler ?? ''}
            oninput={(e) => onupdatestep?.(selectedStep.id, { handler: (e.currentTarget as HTMLInputElement).value })}
            class="h-8 w-full rounded-md border border-border bg-background px-2.5 font-mono text-xs text-foreground"
          />
        </div>
      {/if}

      {#if varPickerOpen && !readOnly}
        <div class="rounded-lg border border-primary/40 bg-background p-2 space-y-1 max-h-40 overflow-y-auto">
          <div class="text-[10px] font-semibold uppercase text-muted-foreground">{t('workflows.insertVar')}</div>
          {#each variableOptions as v}
            <button
              type="button"
              onclick={() => insertVariable(v.expr, v.token)}
              class="flex w-full items-center justify-between rounded px-2 py-1 text-left text-[11px] hover:bg-muted"
            >
              <span class="text-foreground">{v.label}</span>
              <span class="font-mono text-[10px] text-muted-foreground">{v.expr}</span>
            </button>
          {/each}
        </div>
      {/if}

      <!-- Graph Wiring Selectors -->
      <div class="space-y-2 border-t border-border/60 pt-3">
        {#if selectedStep.action === 'if_else'}
          <div class="space-y-1">
            <label for="wf-edge-yes" class="font-medium text-emerald-500">{t('workflows.branchYes')} →</label>
            <select
              id="wf-edge-yes"
              disabled={readOnly}
              value={selectedStep.on_true ?? ''}
              onchange={(e) => onupdatestep?.(selectedStep.id, { on_true: (e.currentTarget as HTMLSelectElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2 text-xs text-foreground"
            >
              <option value={TERMINAL_EDGE}>{t('workflows.endBranch')}</option>
              {#each otherSteps as os (os.id)}
                <option value={os.id}>{stepTitle(os, i18n.locale)} ({os.id})</option>
              {/each}
            </select>
          </div>
          <div class="space-y-1">
            <label for="wf-edge-no" class="font-medium text-muted-foreground">{t('workflows.branchNo')} →</label>
            <select
              id="wf-edge-no"
              disabled={readOnly}
              value={selectedStep.on_false ?? ''}
              onchange={(e) => onupdatestep?.(selectedStep.id, { on_false: (e.currentTarget as HTMLSelectElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2 text-xs text-foreground"
            >
              <option value={TERMINAL_EDGE}>{t('workflows.endBranch')}</option>
              {#each otherSteps as os (os.id)}
                <option value={os.id}>{stepTitle(os, i18n.locale)} ({os.id})</option>
              {/each}
            </select>
          </div>
        {:else}
          <div class="space-y-1">
            <label for="wf-edge-next" class="font-medium text-foreground">{t('workflows.nextStep')}</label>
            <select
              id="wf-edge-next"
              disabled={readOnly}
              value={selectedStep.next ?? ''}
              onchange={(e) => onupdatestep?.(selectedStep.id, { next: (e.currentTarget as HTMLSelectElement).value })}
              class="h-8 w-full rounded-md border border-border bg-background px-2 text-xs text-foreground"
            >
              <option value="">{t('workflows.endBranch')}</option>
              {#each otherSteps as os (os.id)}
                <option value={os.id}>{stepTitle(os, i18n.locale)} ({os.id})</option>
              {/each}
            </select>
          </div>
        {/if}
      </div>

      {#if !readOnly && draft.steps.length > 1}
        <div class="pt-2 border-t border-border/60">
          <Button variant="danger" size="sm" onclick={() => ondeletestep?.(selectedStep.id)}>
            {t('workflows.deleteStep')}
          </Button>
        </div>
      {/if}
    </div>
  {:else}
    <!-- Mode 1: Overview & Readiness Checklist -->
    <div class="border-b border-border px-4 py-3 space-y-1">
      <div class="text-sm font-semibold text-foreground">{draft.name || draft.id}</div>
      {#if draft.description}
        <p class="text-xs text-muted-foreground">{draft.description}</p>
      {/if}
    </div>
    <div class="flex-1 overflow-y-auto p-4 space-y-4">
      <div class="rounded-lg border p-3 {issues.length === 0 ? 'border-emerald-500/30 bg-emerald-500/5' : 'border-destructive/30 bg-destructive/5'}">
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs font-semibold {issues.length === 0 ? 'text-emerald-500' : 'text-destructive'}">
            {issues.length === 0 ? t('workflows.readyToPublish') : t('workflows.toFix', { count: issues.length })}
          </span>
          <Badge variant="outline" size="sm">
            {draft.steps.length}
          </Badge>
        </div>
        {#if issues.length === 0}
          <p class="mt-1.5 text-[11px] text-muted-foreground">{t('workflows.noIssuesChecklist')}</p>
        {:else}
          <ul class="mt-2 space-y-1.5">
            {#each issues as iss}
              <li>
                <button
                  type="button"
                  onclick={() => onselect?.(iss.step_id || 'trigger')}
                  class="flex w-full items-start gap-2 rounded-md border border-destructive/20 bg-background/80 px-2 py-1.5 text-left text-[11px] hover:border-destructive/50"
                >
                  <span class="font-mono font-semibold text-destructive">{iss.step_id || 'trigger'}</span>
                  <span class="text-foreground">{iss.message}</span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>

      <p class="text-xs text-muted-foreground leading-relaxed">{t('workflows.overviewHints')}</p>

      {#if !readOnly}
        <Button variant="outline" size="sm" onclick={() => onopencatalog?.()}>
          + {t('workflows.addBlock')} (B)
        </Button>
      {/if}
    </div>
  {/if}
</aside>
