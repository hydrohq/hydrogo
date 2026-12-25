<script lang="ts">
  import Badge from '$lib/components/ui/Badge.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { statusLabel } from '$lib/i18n/labels';
  import { usesDrafts } from './publication';
  import { actionButtonClasses } from './confirm';
  import type { Collection } from '$lib/api/types';

  interface Props {
    collection: Collection;
    isNew: boolean;
    saving: boolean;
    version?: unknown;
    status?: string;
    currentState?: string;
    stateSteps: Array<{ to: string; label?: string; style?: string }>;
    hideStateButtons?: boolean;
    onChangeState: (to: string) => void;
    onOpenRevisions: () => void;
  }

  let {
    collection,
    isNew,
    saving,
    version,
    status,
    currentState,
    stateSteps,
    hideStateButtons = false,
    onChangeState,
    onOpenRevisions,
  }: Props = $props();

  const visible = $derived(
    Boolean(
      collection.workflow?.enabled ||
        usesDrafts(collection) ||
        (collection.revisions && !isNew) ||
        (!hideStateButtons && stateSteps.length > 0)
    )
  );
</script>

{#if visible}
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-3">
    <div class="flex items-center justify-between gap-2">
      <span class="text-xs font-medium text-muted-foreground">{t('common.status')}</span>
      <div class="flex items-center gap-2">
        {#if version}
          <span class="font-mono text-[11px] text-muted-foreground tabular-nums">v{version}</span>
        {/if}
        {#if collection.workflow?.enabled || usesDrafts(collection)}
          <Badge variant={status === 'published' ? 'success' : 'warning'} size="sm">
            {statusLabel(status || 'draft')}
          </Badge>
        {:else if currentState}
          <Badge variant="outline" size="sm">{currentState}</Badge>
        {/if}
      </div>
    </div>
    {#if !hideStateButtons && stateSteps.length > 0}
      <div class="flex flex-wrap gap-2 pt-1">
        {#each stateSteps as step (step.to)}
          <button
            type="button"
            disabled={saving}
            class={actionButtonClasses(step.style)}
            onclick={() => onChangeState(step.to)}
          >{step.label || t('schema.moveTo', { state: step.to })}</button>
        {/each}
      </div>
    {/if}
    {#if collection.revisions && !isNew}
      <button
        type="button"
        class="w-full h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer"
        onclick={onOpenRevisions}
      >{t('schema.revisions')}</button>
    {/if}
  </div>
{/if}
