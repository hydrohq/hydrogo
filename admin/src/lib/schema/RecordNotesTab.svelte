<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';

  export interface NoteAttachmentRef {
    id: string;
    filename?: string;
  }

  export interface RecordNoteItem {
    id: string;
    collection_id: string;
    record_id: string;
    author_actor: string;
    body: string;
    attachments?: NoteAttachmentRef[];
    mentions?: string[];
    pinned: boolean;
    assignee_id?: string;
    due_at?: string;
    completed_at?: string;
    created_at: string;
    updated_at: string;
  }

  interface Props {
    notesEndpoint: string;
    notes: RecordNoteItem[];
    loading?: boolean;
    error?: string | null;
    onchange?: () => void;
  }

  let { notesEndpoint, notes, loading = false, error = null, onchange }: Props = $props();

  let draftBody = $state('');
  let draftAssignee = $state('');
  let draftDue = $state('');
  let draftPinned = $state(false);
  let submitting = $state(false);
  let actionError = $state<string | null>(null);
  let editingId = $state<string | null>(null);
  let editingBody = $state('');

  function formatTime(iso: string): string {
    try {
      return new Date(iso).toLocaleString();
    } catch {
      return iso;
    }
  }

  function formatDate(iso: string): string {
    try {
      return new Date(iso).toLocaleDateString();
    } catch {
      return iso;
    }
  }

  async function submitNote(e: Event) {
    e.preventDefault();
    const body = draftBody.trim();
    if (!body || !notesEndpoint) return;
    submitting = true;
    actionError = null;
    try {
      await api.post(notesEndpoint, {
        body,
        pinned: draftPinned,
        assignee_id: draftAssignee.trim() || undefined,
        due_at: draftDue.trim() || undefined,
      });
      draftBody = '';
      draftAssignee = '';
      draftDue = '';
      draftPinned = false;
      onchange?.();
    } catch (err) {
      actionError = err instanceof ApiClientError ? err.message : t('schema.notes.errCreate');
    } finally {
      submitting = false;
    }
  }

  async function patchNote(noteId: string, payload: Record<string, unknown>) {
    actionError = null;
    try {
      await api.patch(`${notesEndpoint}/${encodeURIComponent(noteId)}`, payload);
      editingId = null;
      onchange?.();
    } catch (err) {
      actionError = err instanceof ApiClientError ? err.message : t('schema.notes.errUpdate');
    }
  }

  async function removeNote(noteId: string) {
    const ok = await confirmAction({
      title: t('schema.notes.confirmDeleteTitle'),
      description: t('schema.notes.confirmDeleteDesc'),
      confirmLabel: t('common.delete'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    actionError = null;
    try {
      await api.delete(`${notesEndpoint}/${encodeURIComponent(noteId)}`);
      onchange?.();
    } catch (err) {
      actionError = err instanceof ApiClientError ? err.message : t('schema.notes.errDelete');
    }
  }
</script>

<div class="space-y-3">
  <form onsubmit={submitNote} class="space-y-2 rounded-lg border border-border bg-background/60 p-3">
    <textarea
      bind:value={draftBody}
      rows="2"
      placeholder={t('schema.notes.placeholder')}
      aria-label={t('schema.notes.placeholder')}
      class="w-full resize-y rounded-md border border-input bg-background px-2.5 py-2 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
    ></textarea>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
      <input
        type="text"
        bind:value={draftAssignee}
        placeholder={t('schema.notes.assignee')}
        aria-label={t('schema.notes.assignee')}
        class="h-8 rounded-md border border-input bg-background px-2 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
      />
      <input
        type="date"
        bind:value={draftDue}
        aria-label={t('schema.notes.dueDate')}
        class="h-8 rounded-md border border-input bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
      />
    </div>
    <div class="flex items-center justify-between gap-2">
      <label class="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground cursor-pointer select-none">
        <input type="checkbox" bind:checked={draftPinned} class="rounded border-input" />
        <span>{t('schema.notes.pin')}</span>
      </label>
      <button
        type="submit"
        disabled={submitting || !draftBody.trim()}
        class="h-7 px-3 rounded-md bg-primary text-primary-foreground text-xs font-medium disabled:opacity-50 cursor-pointer"
      >{submitting ? t('schema.notes.saving') : t('schema.notes.add')}</button>
    </div>
  </form>

  {#if actionError || error}
    <p class="text-xs text-destructive">{actionError || error}</p>
  {/if}

  {#if loading}
    <div class="text-xs text-muted-foreground">{t('schema.activity.loading')}</div>
  {:else if notes.length === 0}
    <div class="text-xs text-muted-foreground">{t('schema.notes.empty')}</div>
  {:else}
    <div class="space-y-2.5">
      {#each notes as note (note.id)}
        <div class="rounded-lg border border-border bg-background/50 p-3 space-y-2 text-xs">
          <div class="flex items-start justify-between gap-2">
            <div class="flex flex-wrap items-center gap-1.5 min-w-0">
              <span class="font-medium text-foreground truncate">{note.author_actor || t('schema.notes.staff')}</span>
              {#if note.pinned}
                <Badge variant="outline" size="sm">{t('schema.notes.pinned')}</Badge>
              {/if}
            </div>
            <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(note.created_at)}</span>
          </div>

          {#if editingId === note.id}
            <div class="space-y-2">
              <textarea
                bind:value={editingBody}
                rows="2"
                class="w-full rounded-md border border-input bg-background px-2 py-1.5 text-xs text-foreground"
              ></textarea>
              <div class="flex items-center gap-2">
                <button
                  type="button"
                  onclick={() => patchNote(note.id, { body: editingBody })}
                  class="h-6 px-2.5 rounded bg-primary text-primary-foreground text-[11px] font-medium cursor-pointer"
                >{t('common.save')}</button>
                <button
                  type="button"
                  onclick={() => { editingId = null; }}
                  class="h-6 px-2.5 rounded border border-input text-[11px] cursor-pointer"
                >{t('common.cancel')}</button>
              </div>
            </div>
          {:else}
            <p class="whitespace-pre-wrap break-words text-xs text-foreground leading-relaxed">{note.body}</p>
          {/if}

          {#if note.mentions && note.mentions.length > 0}
            <div class="flex flex-wrap gap-1">
              {#each note.mentions as handle (handle)}
                <span class="rounded bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary">@{handle}</span>
              {/each}
            </div>
          {/if}

          {#if note.attachments && note.attachments.length > 0}
            <div class="flex flex-wrap gap-1">
              {#each note.attachments as att (att.id)}
                <span class="rounded border border-border bg-card px-1.5 py-0.5 text-[10px] text-muted-foreground">{att.filename || att.id}</span>
              {/each}
            </div>
          {/if}

          {#if note.assignee_id || note.due_at}
            <div class="flex items-center gap-2 rounded border border-border bg-card px-2 py-1.5 text-[11px]">
              <input
                type="checkbox"
                checked={Boolean(note.completed_at)}
                aria-label={t('schema.notes.completeTask')}
                onchange={(e) => patchNote(note.id, { completed: (e.currentTarget as HTMLInputElement).checked })}
                class="rounded border-input cursor-pointer"
              />
              <span class={note.completed_at ? 'line-through text-muted-foreground' : 'text-foreground'}>
                {note.assignee_id || t('schema.notes.task')}
                {#if note.due_at}
                  <span class="text-muted-foreground"> · {formatDate(note.due_at)}</span>
                {/if}
              </span>
            </div>
          {/if}

          <div class="flex items-center gap-3 pt-0.5 text-[11px] text-muted-foreground">
            <button
              type="button"
              onclick={() => patchNote(note.id, { pinned: !note.pinned })}
              class="hover:text-foreground cursor-pointer"
            >{note.pinned ? t('schema.notes.unpin') : t('schema.notes.pin')}</button>
            <button
              type="button"
              onclick={() => { editingId = note.id; editingBody = note.body; }}
              class="hover:text-foreground cursor-pointer"
            >{t('common.edit')}</button>
            <button
              type="button"
              onclick={() => removeNote(note.id)}
              class="hover:text-destructive cursor-pointer"
            >{t('common.delete')}</button>
          </div>
        </div>
      {/each}
    </div>
  {/if}
</div>
