<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import RecordNotesTab, { type RecordNoteItem } from './RecordNotesTab.svelte';
  import RecordCommsPanel from './RecordCommsPanel.svelte';
  import { formatDateTime, isDateTimeString } from './format';

  export interface ActivityChangeItem {
    field: string;
    label?: string;
    from?: unknown;
    to?: unknown;
  }

  export interface ActivityEntryItem {
    kind: string;
    id?: string;
    action: string;
    actor?: string;
    at: string;
    version?: number;
    changes?: ActivityChangeItem[];
  }

  interface Props {
    endpoint: string;
    recordId?: string;
  }

  type TabId = 'all' | 'notes' | 'history';

  let { endpoint, recordId }: Props = $props();

  let activeTab = $state<TabId>('all');
  let entries = $state<ActivityEntryItem[]>([]);
  let hasMore = $state(false);
  let loading = $state(false);
  let loadingMore = $state(false);
  let error = $state<string | null>(null);

  let notes = $state<RecordNoteItem[]>([]);
  let notesLoading = $state(false);
  let notesError = $state<string | null>(null);

  const baseUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/activity` : ''
  );
  const notesUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/notes` : ''
  );

  type TimelineRow =
    | { kind: 'note'; pinned: boolean; at: string; note: RecordNoteItem }
    | { kind: 'history'; pinned: boolean; at: string; entry: ActivityEntryItem };

  const mergedTimeline = $derived.by<TimelineRow[]>(() => {
    const rows: TimelineRow[] = [
      ...notes.map((n): TimelineRow => ({ kind: 'note', pinned: n.pinned, at: n.created_at, note: n })),
      ...entries.map((entry): TimelineRow => ({ kind: 'history', pinned: false, at: entry.at, entry })),
    ];
    rows.sort((a, b) => {
      if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
      return new Date(b.at).getTime() - new Date(a.at).getTime();
    });
    return rows;
  });

  function formatValue(val: unknown): string {
    if (val === null || val === undefined || val === '') return '—';
    if (typeof val === 'object') return JSON.stringify(val);
    if (isDateTimeString(val)) return formatDateTime(val);
    return String(val);
  }

  function formatTime(iso: string): string {
    try {
      return new Date(iso).toLocaleString();
    } catch {
      return iso;
    }
  }

  async function loadPage(url: string, offset: number, append: boolean) {
    if (append) loadingMore = true;
    else loading = true;
    error = null;
    try {
      const res = await api.get<{
        data: ActivityEntryItem[];
        metadata?: { has_more?: boolean };
        meta?: { has_more?: boolean };
      }>(url, { params: { limit: 20, offset } });
      const batch = Array.isArray(res?.data) ? res.data : [];
      entries = append ? [...entries, ...batch] : batch;
      // The API envelope is `metadata`; `meta` stays as a fallback for older
      // responses so a page would never stop paging.
      hasMore = Boolean(res?.metadata?.has_more ?? res?.meta?.has_more);
    } catch (err) {
      if (err instanceof ApiClientError && err.status === 404) {
        entries = [];
        hasMore = false;
        return;
      }
      error = err instanceof ApiClientError ? err.message : t('schema.activity.errLoad');
    } finally {
      loading = false;
      loadingMore = false;
    }
  }

  async function loadNotes(url: string) {
    notesLoading = true;
    notesError = null;
    try {
      const res = await api.get<{ data: RecordNoteItem[] }>(url, { params: { limit: 50, offset: 0 } });
      notes = Array.isArray(res?.data) ? res.data : [];
    } catch (err) {
      if (err instanceof ApiClientError && (err.status === 404 || err.status === 501)) {
        notes = [];
        return;
      }
      notesError = err instanceof ApiClientError ? err.message : t('schema.notes.errLoad');
    } finally {
      notesLoading = false;
    }
  }

  $effect(() => {
    if (!baseUrl) {
      entries = [];
      hasMore = false;
      notes = [];
      return;
    }
    void loadPage(baseUrl, 0, false);
    void loadNotes(notesUrl);
  });
</script>

{#if recordId}
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-3">
    <div class="flex items-center justify-between gap-2">
      <div class="text-xs font-semibold text-foreground">{t('schema.activity.title')}</div>
    </div>

    <div role="tablist" class="inline-flex w-full rounded-lg border border-border bg-background/60 p-0.5 text-[11px]">
      {#each [
        { id: 'all' as TabId, label: t('schema.activity.tabAll') },
        { id: 'notes' as TabId, label: notes.length > 0 ? `${t('schema.activity.tabNotes')} (${notes.length})` : t('schema.activity.tabNotes') },
        { id: 'history' as TabId, label: t('schema.activity.tabHistory') },
      ] as tab (tab.id)}
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === tab.id}
          onclick={() => { activeTab = tab.id; }}
          class="flex-1 h-7 rounded-md font-medium transition-colors cursor-pointer {activeTab === tab.id ? 'bg-card text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}"
        >{tab.label}</button>
      {/each}
    </div>

    {#if activeTab === 'notes'}
      <RecordNotesTab
        notesEndpoint={notesUrl}
        {notes}
        loading={notesLoading}
        error={notesError}
        onchange={() => notesUrl && loadNotes(notesUrl)}
      />
    {:else if activeTab === 'history'}
      {#if loading}
        <div class="text-xs text-muted-foreground">{t('schema.activity.loading')}</div>
      {:else if error}
        <p class="text-xs text-destructive">{error}</p>
      {:else if entries.length === 0}
        <div class="text-xs text-muted-foreground">{t('schema.activity.empty')}</div>
      {:else}
        <div class="space-y-3">
          {#each entries as entry, idx (`${entry.kind}-${entry.id ?? idx}-${entry.at}`)}
            <div class="border-l-2 border-border pl-3 space-y-1 text-xs">
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="font-medium text-foreground truncate">{entry.action}</span>
                  {#if entry.version}
                    <Badge variant="outline" size="sm">v{entry.version}</Badge>
                  {/if}
                </div>
                <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(entry.at)}</span>
              </div>
              {#if entry.actor}
                <div class="text-[11px] text-muted-foreground">{entry.actor}</div>
              {/if}
              {#if entry.changes && entry.changes.length > 0}
                <div class="space-y-0.5 pt-1">
                  {#each entry.changes as change (change.field)}
                    <div class="text-[11px] text-muted-foreground">
                      <span class="font-medium text-foreground">{change.label || change.field}:</span>
                      <span>{formatValue(change.from)}</span>
                      <span> → </span>
                      <span class="text-foreground">{formatValue(change.to)}</span>
                    </div>
                  {/each}
                </div>
              {/if}
            </div>
          {/each}
        </div>
        {#if hasMore}
          <button
            type="button"
            disabled={loadingMore}
            onclick={() => baseUrl && loadPage(baseUrl, entries.length, true)}
            class="w-full h-8 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground cursor-pointer transition-colors disabled:opacity-50"
          >{loadingMore ? t('schema.activity.loading') : t('schema.activity.loadMore')}</button>
        {/if}
      {/if}
    {:else}
      {#if loading && notesLoading}
        <div class="text-xs text-muted-foreground">{t('schema.activity.loading')}</div>
      {:else if mergedTimeline.length === 0}
        <div class="text-xs text-muted-foreground">{t('schema.activity.empty')}</div>
      {:else}
        <div class="space-y-3">
          {#each mergedTimeline as row, idx (`${row.kind}-${row.kind === 'note' ? row.note.id : (row.entry.id ?? idx)}-${row.at}`)}
            {#if row.kind === 'note'}
              <div class="rounded-lg border border-border bg-background/50 p-2.5 space-y-1 text-xs">
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-1.5 min-w-0">
                    <span class="font-medium text-foreground truncate">{row.note.author_actor || t('schema.notes.staff')}</span>
                    {#if row.note.pinned}
                      <Badge variant="outline" size="sm">{t('schema.notes.pinned')}</Badge>
                    {/if}
                  </div>
                  <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(row.note.created_at)}</span>
                </div>
                <p class="whitespace-pre-wrap break-words text-xs text-foreground">{row.note.body}</p>
              </div>
            {:else}
              <div class="border-l-2 border-border pl-3 space-y-1 text-xs">
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-1.5 min-w-0">
                    <span class="font-medium text-foreground truncate">{row.entry.action}</span>
                    {#if row.entry.version}
                      <Badge variant="outline" size="sm">v{row.entry.version}</Badge>
                    {/if}
                  </div>
                  <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(row.entry.at)}</span>
                </div>
                {#if row.entry.actor}
                  <div class="text-[11px] text-muted-foreground">{row.entry.actor}</div>
                {/if}
              </div>
            {/if}
          {/each}
        </div>
        {#if hasMore}
          <button
            type="button"
            disabled={loadingMore}
            onclick={() => baseUrl && loadPage(baseUrl, entries.length, true)}
            class="w-full h-8 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground cursor-pointer transition-colors disabled:opacity-50"
          >{loadingMore ? t('schema.activity.loading') : t('schema.activity.loadMore')}</button>
        {/if}
      {/if}
    {/if}
    <RecordCommsPanel {endpoint} {recordId} />
  </div>
{/if}
