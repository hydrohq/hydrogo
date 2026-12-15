<script lang="ts">
  import type { WorkflowDefinition, WorkflowVersion } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import { t } from '$lib/i18n/index.svelte';

  interface Props {
    draft: WorkflowDefinition;
    versions: WorkflowVersion[];
    yamlText: string;
    readOnly?: boolean;
    onchangemeta?: (patch: { name?: string; description?: string }) => void;
    onrestoreversion?: (version: number) => void;
    ondeleteworkflow?: () => void;
  }

  let {
    draft,
    versions,
    yamlText,
    readOnly = false,
    onchangemeta,
    onrestoreversion,
    ondeleteworkflow,
  }: Props = $props();

  let copied = $state(false);
  let confirmingDelete = $state(false);

  async function copyYaml() {
    try {
      await navigator.clipboard.writeText(yamlText || '');
      copied = true;
      setTimeout(() => { copied = false; }, 1800);
    } catch {
      // Clipboard blocked in non-HTTPS headless context; ignore gracefully.
    }
  }
</script>

<div class="grid gap-5 lg:grid-cols-2">
  <div class="space-y-5">
    <section class="rounded-xl border border-border bg-card p-4 space-y-3">
      <h2 class="text-sm font-semibold text-foreground">{t('workflows.settingsTab')}</h2>
      <div class="space-y-1">
        <label for="wf-meta-id" class="text-xs font-medium text-muted-foreground">{t('workflows.idLabel')}</label>
        <input
          id="wf-meta-id"
          type="text"
          readonly
          value={draft.id}
          class="h-8 w-full rounded-md border border-border bg-muted/40 px-2.5 font-mono text-xs text-muted-foreground"
        />
      </div>
      <div class="space-y-1">
        <label for="wf-meta-name" class="text-xs font-medium text-foreground">{t('workflows.nameLabel')}</label>
        <input
          id="wf-meta-name"
          type="text"
          disabled={readOnly}
          value={draft.name ?? ''}
          oninput={(e) => onchangemeta?.({ name: (e.currentTarget as HTMLInputElement).value })}
          class="h-8 w-full rounded-md border border-border bg-background px-2.5 text-xs text-foreground disabled:opacity-60"
        />
      </div>
      <div class="space-y-1">
        <label for="wf-meta-desc" class="text-xs font-medium text-foreground">Description</label>
        <textarea
          id="wf-meta-desc"
          rows={2}
          disabled={readOnly}
          value={draft.description ?? ''}
          oninput={(e) => onchangemeta?.({ description: (e.currentTarget as HTMLTextAreaElement).value })}
          class="w-full rounded-md border border-border bg-background p-2.5 text-xs text-foreground disabled:opacity-60"
        ></textarea>
      </div>
    </section>

    <section class="rounded-xl border border-border bg-card p-4 space-y-3">
      <div class="flex items-center justify-between">
        <h2 class="text-sm font-semibold text-foreground">{t('workflows.versionHistory')}</h2>
        <Badge variant="outline" size="sm">{versions.length}</Badge>
      </div>
      {#if versions.length === 0}
        <p class="text-xs text-muted-foreground">{t('workflows.noVersions')}</p>
      {:else}
        <div class="divide-y divide-border/60">
          {#each versions as v (v.id)}
            <div class="flex items-center justify-between gap-3 py-2">
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <span class="font-mono text-xs font-semibold text-foreground">v{v.version}</span>
                  {#if v.published_by}
                    <span class="truncate text-xs text-muted-foreground">{v.published_by}</span>
                  {/if}
                </div>
                <div class="text-[11px] text-muted-foreground">{new Date(v.created_at).toLocaleString()}</div>
              </div>
              {#if !readOnly}
                <Button variant="outline" size="sm" onclick={() => onrestoreversion?.(v.version)}>
                  {t('workflows.restoreVersion')}
                </Button>
              {/if}
            </div>
          {/each}
        </div>
      {/if}
    </section>

    {#if !readOnly}
      <section class="rounded-xl border border-destructive/30 bg-destructive/5 p-4 space-y-2.5">
        <div class="flex items-center justify-between gap-3">
          <p class="text-xs text-muted-foreground">{t('workflows.deleteConfirm')}</p>
          {#if confirmingDelete}
            <div class="flex items-center gap-2 shrink-0">
              <Button variant="ghost" size="sm" onclick={() => { confirmingDelete = false; }}>
                {t('workflows.cancel')}
              </Button>
              <Button variant="danger" size="sm" onclick={() => { confirmingDelete = false; ondeleteworkflow?.(); }}>
                {t('workflows.deleteWorkflow')}
              </Button>
            </div>
          {:else}
            <Button variant="danger" size="sm" onclick={() => { confirmingDelete = true; }}>
              {t('workflows.deleteWorkflow')}
            </Button>
          {/if}
        </div>
      </section>
    {/if}
  </div>

  <section class="rounded-xl border border-border bg-card p-4 space-y-3">
    <div class="flex items-center justify-between">
      <h2 class="text-sm font-semibold text-foreground">{t('workflows.yamlExport')}</h2>
      <Button variant="outline" size="sm" onclick={() => void copyYaml()}>
        {copied ? t('workflows.copiedYaml') : t('workflows.copyYaml')}
      </Button>
    </div>
    <pre class="max-h-[420px] overflow-auto rounded-lg border border-border bg-muted/30 p-3 font-mono text-xs text-foreground">{yamlText}</pre>
  </section>
</div>
