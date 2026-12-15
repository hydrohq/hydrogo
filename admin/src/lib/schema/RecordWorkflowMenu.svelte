<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import type { ApiResponse, WorkflowDefinition } from '$lib/api/types';
  import { auth } from '$lib/stores/auth.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  interface Props {
    collectionId: string;
    recordId: string;
    recordData: Record<string, unknown>;
    onTriggered?: (message: string) => void;
    onError?: (message: string) => void;
  }

  let { collectionId, recordId, recordData, onTriggered, onError }: Props = $props();

  let open = $state(false);
  let loading = $state(false);
  let runningId = $state<string | null>(null);
  let workflows = $state<WorkflowDefinition[]>([]);
  let fetched = $state(false);
  let containerEl = $state<HTMLDivElement | null>(null);

  const visible = $derived(
    schema.modules?.workflows === true &&
      auth.hasPermission('admin.operations.manage') &&
      Boolean(recordId)
  );

  const sortedWorkflows = $derived.by(() => {
    const enabled = workflows.filter((w) => w.enabled !== false);
    return [...enabled].sort((a, b) => {
      const aMan = a.trigger?.manual ? 0 : 1;
      const bMan = b.trigger?.manual ? 0 : 1;
      if (aMan !== bMan) return aMan - bMan;
      return (a.name || a.id).localeCompare(b.name || b.id);
    });
  });

  async function toggleMenu() {
    open = !open;
    if (open && !fetched) {
      loading = true;
      try {
        const res = await api.get<ApiResponse<{ workflows: WorkflowDefinition[] }>>(
          '/api/v1/admin/workflows'
        );
        workflows = Array.isArray(res?.data?.workflows) ? res.data.workflows : [];
        fetched = true;
      } catch (err) {
        onError?.(err instanceof ApiClientError ? err.message : t('schema.err.load'));
      } finally {
        loading = false;
      }
    }
  }

  async function triggerWorkflow(wf: WorkflowDefinition) {
    runningId = wf.id;
    try {
      const payload = {
        collection: collectionId,
        record_id: recordId,
        record: JSON.parse(JSON.stringify(recordData ?? {})),
      };
      await api.post(`/api/v1/admin/workflows/${encodeURIComponent(wf.id)}/trigger`, payload);
      open = false;
      onTriggered?.(t('schema.workflow.triggered', { name: wf.name || wf.id }));
    } catch (err) {
      onError?.(err instanceof ApiClientError ? err.message : t('schema.err.saveItem'));
    } finally {
      runningId = null;
    }
  }

  function handleWindowClick(e: MouseEvent) {
    if (!open || !containerEl) return;
    if (!containerEl.contains(e.target as Node)) {
      open = false;
    }
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') {
      open = false;
    }
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} />

{#if visible}
  <div class="relative" bind:this={containerEl}>
    <button
      type="button"
      aria-expanded={open}
      aria-haspopup="menu"
      data-testid="record-workflow-trigger"
      onclick={toggleMenu}
      class="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer shadow-xs whitespace-nowrap"
    >
      <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <polygon points="6 3 20 12 6 21 6 3"></polygon>
      </svg>
      <span>{t('schema.workflow.runAction')}</span>
    </button>

    {#if open}
      <div
        role="menu"
        aria-label={t('schema.workflow.runTitle')}
        class="absolute right-0 mt-1.5 z-40 w-72 rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-1.5 space-y-1"
      >
        <div class="px-2.5 py-1.5 text-[11px] font-medium text-muted-foreground border-b border-border/60">
          {t('schema.workflow.runTitle')}
        </div>

        {#if loading}
          <div class="px-3 py-4 text-center text-xs text-muted-foreground">{t('common.loading')}</div>
        {:else if sortedWorkflows.length === 0}
          <div class="px-3 py-4 text-center text-xs text-muted-foreground space-y-2">
            <p>{t('schema.workflow.empty')}</p>
            <button
              type="button"
              class="text-xs font-medium text-primary hover:underline cursor-pointer"
              onclick={() => {
                open = false;
                router.navigate('/workflows');
              }}
            >{t('schema.workflow.openRuns')} →</button>
          </div>
        {:else}
          <div class="max-h-64 overflow-y-auto space-y-0.5 py-0.5">
            {#each sortedWorkflows as wf (wf.id)}
              <button
                type="button"
                role="menuitem"
                disabled={runningId !== null}
                data-workflow-id={wf.id}
                onclick={() => triggerWorkflow(wf)}
                class="w-full flex items-center justify-between gap-2 px-2.5 py-2 rounded-lg text-left text-xs hover:bg-accent transition-colors cursor-pointer disabled:opacity-50"
              >
                <div class="min-w-0">
                  <div class="font-medium text-foreground truncate">{wf.name || wf.id}</div>
                  {#if wf.description}
                    <div class="text-[11px] text-muted-foreground truncate">{wf.description}</div>
                  {/if}
                </div>
                {#if wf.trigger?.manual}
                  <span class="shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] font-mono text-muted-foreground">
                    {t('schema.workflow.manualTag')}
                  </span>
                {/if}
              </button>
            {/each}
          </div>
          <div class="border-t border-border/60 pt-1 px-2 pb-0.5 flex justify-end">
            <button
              type="button"
              class="text-[11px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
              onclick={() => {
                open = false;
                router.navigate('/workflows');
              }}
            >{t('schema.workflow.openRuns')} →</button>
          </div>
        {/if}
      </div>
    {/if}
  </div>
{/if}
