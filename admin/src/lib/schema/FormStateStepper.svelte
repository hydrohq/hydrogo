<script lang="ts">
  import { auth } from '$lib/stores/auth.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { statusLabel } from '$lib/i18n/labels';
  import ActionInputModal from './ActionInputModal.svelte';
  import type { ActionInput, CollectionStateMachine, Field } from '$lib/api/types';

  interface Props {
    machine: CollectionStateMachine;
    fields: Field[];
    currentState: string;
    saving?: boolean;
    onChangeState: (to: string, inputs?: Record<string, unknown>) => void;
  }

  let { machine, fields, currentState, saving = false, onChangeState }: Props = $props();
  let pendingInput = $state<{ to: string; title: string; inputs: ActionInput[] } | null>(null);

  const stateField = $derived(fields.find((f) => (f.id || f.name) === machine.field));

  function stateLabel(value: string): string {
    if (stateField?.options) {
      for (const opt of stateField.options) {
        if (typeof opt !== 'string' && String(opt.value) === value && opt.label) {
          return opt.label;
        }
      }
    }
    const localized = statusLabel(value);
    if (localized !== value) return localized;
    const spaced = value.replace(/_/g, ' ');
    return spaced.charAt(0).toUpperCase() + spaced.slice(1);
  }

  function isCancelState(value: string): boolean {
    const cancel = machine.amend?.cancel_state;
    if (cancel && value === cancel) return true;
    const low = value.toLowerCase();
    return low === 'cancelled' || low === 'canceled' || low === 'void' || low === 'rejected';
  }

  /** Orders linear workflow states starting from machine.initial, pushing terminal cancel states last. */
  const orderedStates = $derived.by(() => {
    const seen = new Set<string>();
    const mainFlow: string[] = [];
    const terminalFlow: string[] = [];

    const pushState = (s: string) => {
      if (!s || seen.has(s)) return;
      seen.add(s);
      if (isCancelState(s)) terminalFlow.push(s);
      else mainFlow.push(s);
    };

    if (machine.initial) pushState(machine.initial);

    // Follow non-cancel forward path starting from initial.
    let cursor = machine.initial;
    for (let guard = 0; guard < 20 && cursor; guard++) {
      const next = machine.transitions.find(
        (tr) => tr.from === cursor && !isCancelState(tr.to) && !seen.has(tr.to)
      );
      if (!next) break;
      pushState(next.to);
      cursor = next.to;
    }

    for (const tr of machine.transitions) {
      pushState(tr.from);
      pushState(tr.to);
    }
    if (stateField?.options) {
      for (const opt of stateField.options) {
        const val = typeof opt === 'string' ? opt : String(opt.value);
        pushState(val);
      }
    }
    if (currentState) pushState(currentState);
    return [...mainFlow, ...terminalFlow];
  });

  const allowedMap = $derived.by(() => {
    const map = new Map<string, { permission?: string; label?: string; style?: string; inputs?: ActionInput[] }>();
    for (const tr of machine.transitions) {
      if (tr.from === currentState) {
        map.set(tr.to, { permission: tr.permission, label: tr.label, style: tr.style, inputs: tr.inputs });
      }
    }
    return map;
  });

  const currentIdx = $derived(orderedStates.indexOf(currentState));
  const currentIsCancel = $derived(isCancelState(currentState));
</script>

{#if orderedStates.length > 0}
  <div
    class="rounded-xl border border-border bg-card px-4 py-2.5 shadow-xs overflow-x-auto"
    data-testid="form-state-stepper"
    aria-label={t('schema.stepper.label')}
  >
    <div class="flex items-center gap-1.5 min-w-max">
      {#each orderedStates as stage, idx (stage)}
        {@const isCurrent = stage === currentState}
        {@const allowed = allowedMap.get(stage)}
        {@const canClick = Boolean(
          allowed && !saving && (!allowed.permission || auth.hasPermission(allowed.permission))
        )}
        {@const isDone = !currentIsCancel && currentIdx > idx && !isCancelState(stage)}
        {@const stageIsCancel = isCancelState(stage) || allowed?.style === 'danger'}
        {@const stageText = allowed?.label || stateLabel(stage)}

        {#if idx > 0}
          <svg
            class="size-3.5 shrink-0 text-muted-foreground/45"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            aria-hidden="true"
          ><path d="m9 18 6-6-6-6" /></svg>
        {/if}

        <button
          type="button"
          disabled={!canClick}
          data-stage={stage}
          data-current={isCurrent ? 'true' : undefined}
          title={canClick ? t('schema.moveTo', { state: stageText }) : undefined}
          onclick={() => {
            if (!canClick) return;
            if (allowed?.inputs?.length) {
              pendingInput = { to: stage, title: stageText, inputs: allowed.inputs };
            } else {
              onChangeState(stage);
            }
          }}
          class="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md text-xs font-medium whitespace-nowrap transition-colors border {isCurrent
            ? stageIsCancel
              ? 'border-destructive/40 bg-destructive/10 text-destructive shadow-xs'
              : 'border-primary/40 bg-primary/10 text-foreground shadow-xs'
            : isDone
              ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
              : canClick
                ? allowed?.style === 'danger'
                  ? 'border-destructive/40 bg-destructive/10 hover:bg-destructive/20 text-destructive cursor-pointer'
                  : 'border-input bg-background hover:bg-accent hover:border-primary/40 text-foreground cursor-pointer'
                : 'border-transparent bg-transparent text-muted-foreground/70 cursor-default'}"
        >
          {#if isDone}
            <svg class="size-3.5 text-emerald-600 dark:text-emerald-400 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
              <polyline points="20 6 9 17 4 12"></polyline>
            </svg>
          {:else}
            <span
              class="size-1.5 rounded-full shrink-0 {isCurrent
                ? stageIsCancel
                  ? 'bg-destructive'
                  : 'bg-primary'
                : canClick
                  ? allowed?.style === 'danger'
                    ? 'bg-destructive'
                    : 'bg-primary/60'
                  : 'bg-muted-foreground/40'}"
            ></span>
          {/if}
          <span>{stageText}</span>
        </button>
      {/each}
    </div>
  </div>
{/if}

{#if pendingInput}
  <ActionInputModal
    open={true}
    title={pendingInput.title}
    inputs={pendingInput.inputs}
    submitting={saving}
    onclose={() => { pendingInput = null; }}
    onsubmit={(values) => {
      const target = pendingInput!.to;
      pendingInput = null;
      onChangeState(target, values);
    }}
  />
{/if}
