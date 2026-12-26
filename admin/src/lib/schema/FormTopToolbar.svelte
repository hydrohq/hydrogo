<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { collectionLabel } from '$lib/i18n/labels';
  import { auth } from '$lib/stores/auth.svelte';
  import { router } from '$lib/router.svelte';
  import type { Collection } from '$lib/api/types';
  import type { PresenceState } from '$lib/presence.svelte';
  import DocumentPresence from '$lib/components/presence/DocumentPresence.svelte';
  import PrintDocumentButton from './PrintDocumentButton.svelte';
  import RecordWorkflowMenu from './RecordWorkflowMenu.svelte';
  import FavoritePinButton from './FavoritePinButton.svelte';
  import { usesDrafts } from './publication';
  import { getRecordNav } from './recordNav';
  import { recordTitle } from './relations';

  interface Props {
    type: string;
    collection: Collection;
    singleton: boolean;
    isNew: boolean;
    recordId?: string;
    endpoint: string;
    saving: boolean;
    presence: PresenceState;
    formData: Record<string, unknown>;
    onDelete: () => void;
    onSave: (targetStatus?: string) => void;
    onWorkflowSuccess: (msg: string) => void;
    onWorkflowError: (msg: string) => void;
  }

  let {
    type,
    collection,
    singleton,
    isNew,
    recordId,
    endpoint,
    saving,
    presence,
    formData,
    onDelete,
    onSave,
    onWorkflowSuccess,
    onWorkflowError,
  }: Props = $props();

  const nav = $derived(
    !singleton && !isNew ? getRecordNav(type, recordId) : null
  );

  const collectionName = $derived(
    collectionLabel(collection.id, collection.singular || collection.label || type, collection.labels)
  );

  const heading = $derived.by(() => {
    if (singleton) return collectionLabel(collection.id, collection.label, collection.labels);
    if (isNew) return t('title.newItem', { name: collectionName });
    const recName = recordTitle(formData, collection.title_field);
    return recName && recName !== recordId ? recName : t('title.editItem', { name: collectionName });
  });
</script>

<div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
  <div class="flex items-start sm:items-center gap-2.5 flex-wrap min-w-0">
    {#if !singleton}
      <button
        type="button"
        onclick={() => router.navigate(`/content/${type}`)}
        class="h-8 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer inline-flex items-center gap-1.5"
      >
        <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m15 18-6-6 6-6" /></svg>
        <span>{t('common.back')}</span>
      </button>
    {/if}

    <div class="flex items-center gap-2 flex-wrap">
      <h1 class="text-base font-semibold tracking-tight text-foreground">{heading}</h1>
      {#if !singleton && !isNew}
        <span class="inline-flex items-center rounded-md bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
          {collectionName}
        </span>
      {/if}
      {#if singleton && collection.description}
        <p class="text-xs text-muted-foreground mt-0.5 max-w-3xl">{collection.description}</p>
      {/if}
    </div>

    {#if nav}
      <div
        class="inline-flex items-center rounded-md border border-input bg-background shadow-xs"
        data-testid="record-stepper"
      >
        <button
          type="button"
          aria-label={t('schema.stepper.prevRecord')}
          disabled={!nav.prevId}
          onclick={() => { if (nav?.prevId) router.navigate(`/content/${type}/${nav.prevId}`); }}
          class="size-7 inline-flex items-center justify-center rounded-l-md text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer transition-colors"
        >
          <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m15 18-6-6 6-6" /></svg>
        </button>
        <span class="px-2 text-[11px] font-medium text-muted-foreground tabular-nums border-x border-border/60">
          {t('schema.stepper.ofCount', { index: nav.index, total: nav.total })}
        </span>
        <button
          type="button"
          aria-label={t('schema.stepper.nextRecord')}
          disabled={!nav.nextId}
          onclick={() => { if (nav?.nextId) router.navigate(`/content/${type}/${nav.nextId}`); }}
          class="size-7 inline-flex items-center justify-center rounded-r-md text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer transition-colors"
        >
          <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m9 18 6-6-6-6" /></svg>
        </button>
      </div>
    {/if}

    {#if !isNew}
      <DocumentPresence {presence} mode="pill" />
    {/if}
  </div>

  <div class="flex flex-wrap items-center gap-2 shrink-0">
    {#if !isNew && recordId && !singleton}
      <FavoritePinButton
        kind="record"
        collectionId={type}
        targetId={recordId}
        label={heading}
        path={`/content/${type}/${recordId}`}
        compact
      />
    {/if}
    {#if !isNew && recordId && collection.source === 'content_type'}
      <RecordWorkflowMenu
        collectionId={type}
        {recordId}
        recordData={formData}
        onTriggered={onWorkflowSuccess}
        onError={onWorkflowError}
      />
      <PrintDocumentButton {endpoint} {recordId} />
    {/if}
    {#if !singleton && !isNew && recordId && auth.hasPermission('admin.content.write')}
      <button
        type="button"
        disabled={saving}
        class="h-8 px-3 rounded-md border border-destructive/30 bg-background hover:bg-destructive/10 text-xs font-medium text-destructive transition-colors cursor-pointer shadow-xs"
        onclick={onDelete}
      >{t('schema.deleteItem')}</button>
    {/if}
    {#if collection.workflow?.enabled || usesDrafts(collection)}
      <button
        type="button"
        disabled={saving}
        class="h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer shadow-xs"
        onclick={() => onSave('draft')}
      >{t('news.editor.saveDraft')}</button>
      <button
        type="button"
        disabled={saving}
        class="h-8 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium transition-colors cursor-pointer shadow-xs"
        onclick={() => onSave('published')}
      >{t('pages.editor.publish')}</button>
    {:else}
      <button
        type="button"
        disabled={saving}
        class="h-8 px-3.5 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium transition-colors cursor-pointer shadow-xs"
        onclick={() => onSave()}
      >{isNew && !singleton ? t('schema.createItem') : t('media.detail.save')}</button>
    {/if}
  </div>
</div>
