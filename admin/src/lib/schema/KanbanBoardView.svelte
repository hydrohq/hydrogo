<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import type { ActionInput, ApiResponse, Collection, ContentItem, KanbanView } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import ActionInputModal from './ActionInputModal.svelte';
  import { kanbanCardTitle, kanbanColumns } from './views';
  import { makeIdempotencyKey } from './calendar';
  import { formatFieldCell } from './format';
  import { humanizeOptionLabel } from './aggregateQuery';

  interface Props {
    collection: Collection;
    endpoint: string;
    items: ContentItem[];
    onOpenRecord: (id: string) => void;
    onMoved?: () => void;
  }

  let { collection, endpoint, items, onOpenRecord, onMoved }: Props = $props();

  const kanban = $derived(collection.views?.kanban as KanbanView);
  const columns = $derived(kanban ? kanbanColumns(collection, kanban) : []);
  const kanbanField = $derived(
    kanban ? (collection.fields ?? []).find((f) => (f.id || f.name) === kanban.field) : undefined,
  );
  const colLabel = (col: string) => humanizeOptionLabel(col, kanbanField?.options);

  let draggedId = $state<string | null>(null);
  let dragOverCol = $state<string | null>(null);
  let optimisticState = $state<Record<string, string>>({});
  let movingId = $state<string | null>(null);
  let moveError = $state<string | null>(null);
  let pendingInput = $state<{ item: ContentItem; targetCol: string; title: string; inputs: ActionInput[] } | null>(null);

  function itemColumn(item: ContentItem): string {
    const id = String(item.id);
    if (optimisticState[id] !== undefined) return optimisticState[id];
    const raw = item[kanban.field];
    return raw === undefined || raw === null ? '' : String(raw);
  }

  function itemsForColumn(col: string): ContentItem[] {
    return items.filter((it) => itemColumn(it) === col);
  }

  async function moveCard(item: ContentItem, targetCol: string, inputs?: Record<string, unknown>) {
    if (!kanban || !targetCol) return;
    const id = String(item.id);
    const currentCol = itemColumn(item);
    if (currentCol === targetCol) return;

    const usesStateMachine = collection.state_machine?.field === kanban.field;
    if (usesStateMachine && !inputs) {
      const step = collection.state_machine?.transitions.find((tr) => tr.from === currentCol && tr.to === targetCol);
      if (step?.inputs?.length) {
        pendingInput = { item, targetCol, title: step.label || colLabel(targetCol), inputs: step.inputs };
        draggedId = null;
        dragOverCol = null;
        return;
      }
    }

    moveError = null;
    movingId = id;
    optimisticState = { ...optimisticState, [id]: targetCol };

    const version = Number(item.version) || 0;

    try {
      const headers = { 'Idempotency-Key': makeIdempotencyKey() };
      if (usesStateMachine) {
        await api.post<ApiResponse<Record<string, unknown>>>(
          `${endpoint}/${encodeURIComponent(id)}/state`,
          { to: targetCol, version, ...(inputs ? { inputs } : {}) },
          { headers }
        );
      } else {
        await api.put<ApiResponse<Record<string, unknown>>>(
          `${endpoint}/${encodeURIComponent(id)}`,
          { [kanban.field]: targetCol, version },
          { headers }
        );
      }
      onMoved?.();
    } catch (err) {
      // Revert optimistic column immediately on server rejection.
      const reverted = { ...optimisticState };
      delete reverted[id];
      optimisticState = reverted;

      if (err instanceof ApiClientError) {
        moveError = err.requestId
          ? `${err.message} (${t('schema.requestId')}: ${err.requestId})`
          : err.message;
      } else {
        moveError = t('schema.kanban.moveFailed');
      }
    } finally {
      movingId = null;
      draggedId = null;
      dragOverCol = null;
    }
  }
</script>

<div class="flex flex-col gap-3">
  {#if moveError}
    <div
      role="alert"
      data-kanban-error="true"
      class="flex items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
    >
      <span>{moveError}</span>
      <button
        type="button"
        class="text-xs font-medium underline cursor-pointer shrink-0"
        onclick={() => { moveError = null; }}
      >×</button>
    </div>
  {/if}

  <div class="grid gap-4 overflow-x-auto pb-2" style="grid-template-columns: repeat({Math.max(columns.length, 1)}, minmax(240px, 1fr));">
    {#each columns as col (col)}
      {@const colItems = itemsForColumn(col)}
      <div
        data-kanban-column={col}
        role="region"
        aria-label={colLabel(col)}
        ondragover={(e) => {
          e.preventDefault();
          dragOverCol = col;
        }}
        ondragleave={() => {
          if (dragOverCol === col) dragOverCol = null;
        }}
        ondrop={(e) => {
          e.preventDefault();
          dragOverCol = null;
          const id = draggedId || e.dataTransfer?.getData('text/plain');
          const found = items.find((it) => String(it.id) === id);
          if (found) void moveCard(found, col);
        }}
        class="flex flex-col rounded-xl border bg-muted/30 p-3 min-h-[280px] transition-colors {dragOverCol === col
          ? 'border-primary bg-primary/5'
          : 'border-border'}"
      >
        <div class="flex items-center justify-between gap-2 pb-2.5 mb-2.5 border-b border-border/70">
          <span class="text-xs font-semibold text-foreground uppercase tracking-wide">{colLabel(col)}</span>
          <span class="inline-flex items-center justify-center rounded-full bg-background border border-border px-2 h-5 text-[11px] font-mono tabular-nums text-muted-foreground">
            {colItems.length}
          </span>
        </div>

        {#if colItems.length === 0}
          <div class="flex-1 flex items-center justify-center text-xs text-muted-foreground/70 py-8">
            {t('schema.kanban.empty')}
          </div>
        {:else}
          <div class="flex flex-col gap-2" role="list">
            {#each colItems as item (item.id)}
              {@const id = String(item.id)}
              <div
                role="listitem"
                draggable={movingId !== id}
                data-kanban-card={id}
                ondragstart={(e) => {
                  draggedId = id;
                  e.dataTransfer?.setData('text/plain', id);
                }}
                class="group rounded-lg border border-border bg-card p-3 shadow-xs hover:border-primary/50 transition-colors {movingId === id ? 'opacity-60' : ''}"
              >
                <button
                  type="button"
                  onclick={() => onOpenRecord(id)}
                  class="w-full text-left cursor-pointer"
                >
                  <div class="text-xs font-medium text-foreground truncate">
                    {kanbanCardTitle(item, kanban, collection.title_field)}
                  </div>

                  {#if kanban.card_fields?.length}
                    <div class="mt-1.5 flex flex-wrap gap-1.5">
                      {#each kanban.card_fields as cf (cf)}
                        {#if item[cf] !== undefined && item[cf] !== null && item[cf] !== ''}
                          {@const cardField = (collection.fields ?? []).find((f) => (f.id || f.name) === cf)}
                          <span class="inline-flex items-center rounded bg-muted px-1.5 py-0.5 text-[11px] text-muted-foreground font-mono truncate max-w-full">
                            {formatFieldCell(cardField?.kind, cardField?.widget, item[cf])}
                          </span>
                        {/if}
                      {/each}
                    </div>
                  {/if}
                </button>

                <div class="mt-2.5 pt-2 border-t border-border/50 flex items-center justify-between gap-2">
                  <select
                    aria-label={t('schema.kanban.moveTo')}
                    value={col}
                    disabled={movingId === id}
                    onchange={(e) => {
                      const nextCol = (e.currentTarget as HTMLSelectElement).value;
                      void moveCard(item, nextCol);
                    }}
                    class="h-6 w-full rounded border border-input bg-background px-1.5 text-[11px] text-muted-foreground focus:outline-none"
                  >
                    {#each columns as opt (opt)}
                      <option value={opt}>{colLabel(opt)}</option>
                    {/each}
                  </select>
                </div>
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {/each}
  </div>
</div>

{#if pendingInput}
  <ActionInputModal
    open={true}
    title={pendingInput.title}
    inputs={pendingInput.inputs}
    submitting={movingId !== null}
    onclose={() => { pendingInput = null; }}
    onsubmit={(values) => {
      const pending = pendingInput!;
      pendingInput = null;
      void moveCard(pending.item, pending.targetCol, values);
    }}
  />
{/if}
