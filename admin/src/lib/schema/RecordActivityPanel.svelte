<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import RecordNotesTab, { type RecordNoteItem } from './RecordNotesTab.svelte';
  import RecordCommsPanel, { type CommunicationItem } from './RecordCommsPanel.svelte';
  import { formatDateTime, isDateTimeString } from './format';
  import { groupByDateBucket, matchesTimelineQuery, type DateBucketKey } from './timelineGroups';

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

  type TabId = 'all' | 'notes' | 'history' | 'comms';
  type StreamFilter = 'all' | 'note' | 'task' | 'history' | 'comm';

  let { endpoint, recordId }: Props = $props();

  let activeTab = $state<TabId>('all');
  let streamFilter = $state<StreamFilter>('all');
  let searchQuery = $state('');
  let collapsedGroups = $state<Record<string, boolean>>({});

  let entries = $state<ActivityEntryItem[]>([]);
  let hasMore = $state(false);
  let loading = $state(false);
  let loadingMore = $state(false);
  let error = $state<string | null>(null);

  let notes = $state<RecordNoteItem[]>([]);
  let notesLoading = $state(false);
  let notesError = $state<string | null>(null);

  let comms = $state<CommunicationItem[]>([]);
  let commsLoading = $state(false);

  const baseUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/activity` : ''
  );
  const notesUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/notes` : ''
  );
  const commsUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/communications` : ''
  );

  type TimelineRow =
    | { kind: 'note'; id: string; at: string; searchText: string; note: RecordNoteItem }
    | { kind: 'task'; id: string; at: string; searchText: string; note: RecordNoteItem }
    | { kind: 'history'; id: string; at: string; searchText: string; entry: ActivityEntryItem }
    | { kind: 'comm'; id: string; at: string; searchText: string; comm: CommunicationItem };

  const pinnedNotes = $derived(notes.filter((n) => n.pinned));

  const allStreamRows = $derived.by<TimelineRow[]>(() => {
    const rows: TimelineRow[] = [];
    for (const n of notes) {
      if (n.pinned) continue;
      const isTask = Boolean(n.assignee_id || n.due_at);
      rows.push({
        kind: isTask ? 'task' : 'note',
        id: n.id,
        at: n.created_at,
        searchText: `${n.author_actor ?? ''} ${n.body} ${n.assignee_id ?? ''}`,
        note: n,
      });
    }
    for (let i = 0; i < entries.length; i++) {
      const entry = entries[i];
      const changeText = (entry.changes ?? []).map((c) => `${c.label || c.field} ${String(c.from ?? '')} ${String(c.to ?? '')}`).join(' ');
      rows.push({
        kind: 'history',
        id: entry.id ?? `h-${i}`,
        at: entry.at,
        searchText: `${entry.action} ${entry.actor ?? ''} ${changeText}`,
        entry,
      });
    }
    for (const c of comms) {
      rows.push({
        kind: 'comm',
        id: c.id,
        at: c.timestamp,
        searchText: `${c.channel} ${c.status} ${c.recipient_masked} ${c.subject ?? ''} ${c.template_key ?? ''}`,
        comm: c,
      });
    }
    rows.sort((a, b) => new Date(b.at).getTime() - new Date(a.at).getTime());
    return rows;
  });

  const streamCounts = $derived.by(() => {
    const counts = { all: allStreamRows.length, note: 0, task: 0, history: 0, comm: 0 };
    for (const r of allStreamRows) counts[r.kind]++;
    return counts;
  });

  const filteredStreamRows = $derived(
    allStreamRows.filter((row) => {
      if (streamFilter !== 'all' && row.kind !== streamFilter) return false;
      return matchesTimelineQuery(row.searchText, searchQuery);
    })
  );

  const groupedStream = $derived(groupByDateBucket(filteredStreamRows));
  const filtersActive = $derived(streamFilter !== 'all' || searchQuery.trim() !== '');

  function bucketLabel(key: DateBucketKey): string {
    if (key === 'today') return t('schema.activity.group.today');
    if (key === 'yesterday') return t('schema.activity.group.yesterday');
    if (key === 'this_week') return t('schema.activity.group.thisWeek');
    if (key === 'unknown') return t('schema.activity.group.older');
    return key;
  }

  function toggleGroup(key: string) {
    collapsedGroups = { ...collapsedGroups, [key]: !collapsedGroups[key] };
  }

  function resetFilters() {
    streamFilter = 'all';
    searchQuery = '';
  }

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

  function commStatusVariant(status: string): 'default' | 'secondary' | 'destructive' | 'outline' {
    if (status === 'sent') return 'secondary';
    if (status === 'failed') return 'destructive';
    return 'outline';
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

  async function loadCommsSummary(url: string) {
    commsLoading = true;
    try {
      const res = await api.get<{ data: CommunicationItem[] }>(url, { params: { limit: 20, offset: 0 } });
      const rows = Array.isArray(res?.data) ? res.data : [];
      comms = rows.filter((item) => Boolean(item && item.id && item.channel && item.status));
    } catch {
      comms = [];
    } finally {
      commsLoading = false;
    }
  }

  $effect(() => {
    if (!baseUrl) {
      entries = [];
      hasMore = false;
      notes = [];
      comms = [];
      return;
    }
    void loadPage(baseUrl, 0, false);
    void loadNotes(notesUrl);
    void loadCommsSummary(commsUrl);
  });
</script>

{#if recordId}
  <div class="hydro-card rounded-2xl border border-border/80 bg-card p-5 space-y-3.5">
    <div class="flex items-center justify-between gap-2">
      <div class="text-xs font-semibold text-foreground">{t('schema.activity.title')}</div>
    </div>

    <div role="tablist" class="inline-flex w-full rounded-full border border-border/80 bg-muted/50 p-0.5 text-[11px]">
      {#each [
        { id: 'all' as TabId, label: t('schema.activity.tabAll') },
        { id: 'notes' as TabId, label: notes.length > 0 ? `${t('schema.activity.tabNotes')} (${notes.length})` : t('schema.activity.tabNotes') },
        { id: 'history' as TabId, label: t('schema.activity.tabHistory') },
        { id: 'comms' as TabId, label: comms.length > 0 ? `${t('schema.activity.tabComms')} (${comms.length})` : t('schema.activity.tabComms') },
      ] as tab (tab.id)}
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === tab.id}
          onclick={() => { activeTab = tab.id; }}
          class="flex-1 h-7 rounded-full font-medium transition-all cursor-pointer truncate px-1.5 {activeTab === tab.id ? 'bg-card text-foreground shadow-2xs' : 'text-muted-foreground hover:text-foreground'}"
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
    {:else if activeTab === 'comms'}
      <RecordCommsPanel {endpoint} {recordId} showEmpty={true} />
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
      {#if pinnedNotes.length > 0}
        <div class="space-y-2 rounded-xl border border-amber-500/25 bg-amber-500/[0.07] p-3">
          <div class="flex items-center gap-1.5 text-[11px] font-semibold text-amber-700 dark:text-amber-400">
            <span class="size-1.5 rounded-full bg-amber-500"></span>
            <span>{t('schema.notes.pinned')}</span>
          </div>
          {#each pinnedNotes as pn (pn.id)}
            <div class="rounded-lg border border-border/75 bg-card p-2.5 space-y-1 text-xs shadow-2xs">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-foreground truncate">{pn.author_actor || t('schema.notes.staff')}</span>
                <span class="text-[10px] text-muted-foreground shrink-0">{formatTime(pn.created_at)}</span>
              </div>
              <p class="whitespace-pre-wrap break-words text-xs text-foreground">{pn.body}</p>
            </div>
          {/each}
        </div>
      {/if}

      {#if allStreamRows.length > 0}
        <div class="flex flex-wrap gap-1">
          {#each [
            { id: 'all' as StreamFilter, label: t('schema.activity.filter.all'), count: streamCounts.all },
            { id: 'note' as StreamFilter, label: t('schema.activity.filter.notes'), count: streamCounts.note },
            { id: 'task' as StreamFilter, label: t('schema.activity.filter.tasks'), count: streamCounts.task },
            { id: 'history' as StreamFilter, label: t('schema.activity.filter.changes'), count: streamCounts.history },
            { id: 'comm' as StreamFilter, label: t('schema.activity.filter.comms'), count: streamCounts.comm },
          ] as chip (chip.id)}
            {#if chip.id === 'all' || chip.count > 0 || streamFilter === chip.id}
              <button
                type="button"
                aria-pressed={streamFilter === chip.id}
                onclick={() => { streamFilter = chip.id; }}
                class="inline-flex h-6 items-center gap-1 rounded-full border px-2 text-[11px] font-medium transition-colors cursor-pointer {streamFilter === chip.id ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-background text-muted-foreground hover:text-foreground hover:bg-accent'}"
              >
                <span>{chip.label}</span>
                <span class="tabular-nums opacity-75">{chip.count}</span>
              </button>
            {/if}
          {/each}
        </div>
      {/if}

      {#if allStreamRows.length > 3}
        <input
          type="search"
          bind:value={searchQuery}
          placeholder={t('schema.activity.searchPlaceholder')}
          aria-label={t('schema.activity.searchPlaceholder')}
          class="h-8 w-full rounded-md border border-input bg-background px-2.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
        />
      {/if}

      {#if loading && notesLoading && commsLoading}
        <div class="text-xs text-muted-foreground">{t('schema.activity.loading')}</div>
      {:else if pinnedNotes.length === 0 && allStreamRows.length === 0}
        <div class="text-xs text-muted-foreground">{t('schema.activity.empty')}</div>
      {:else if filteredStreamRows.length === 0 && filtersActive}
        <div class="rounded-lg border border-dashed border-border p-4 text-center space-y-2">
          <div class="text-xs text-muted-foreground">{t('schema.activity.noMatches')}</div>
          <button
            type="button"
            onclick={resetFilters}
            class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-[11px] font-medium text-foreground cursor-pointer"
          >{t('schema.activity.resetFilters')}</button>
        </div>
      {:else}
        <div class="space-y-3">
          {#each groupedStream as group (group.key)}
            {@const isCollapsed = Boolean(collapsedGroups[group.key])}
            <div class="space-y-2">
              <button
                type="button"
                aria-expanded={!isCollapsed}
                onclick={() => toggleGroup(group.key)}
                class="flex w-full items-center justify-between gap-2 rounded-md px-1 py-0.5 text-[11px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
              >
                <span class="inline-flex items-center gap-1.5">
                  <svg class="size-3 transition-transform {isCollapsed ? '-rotate-90' : ''}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="m6 9 6 6 6-6" />
                  </svg>
                  <span>{bucketLabel(group.key)}</span>
                </span>
                <span class="rounded-full bg-muted px-1.5 py-0.2 text-[10px] tabular-nums">{group.items.length}</span>
              </button>

              {#if !isCollapsed}
                <div class="space-y-2 pl-1">
                  {#each group.items as row (`${row.kind}-${row.id}`)}
                    {#if row.kind === 'note' || row.kind === 'task'}
                      <div class="rounded-lg border border-border bg-background/50 p-2.5 space-y-1 text-xs">
                        <div class="flex items-center justify-between gap-2">
                          <div class="flex items-center gap-1.5 min-w-0">
                            <span class="font-medium text-foreground truncate">{row.note.author_actor || t('schema.notes.staff')}</span>
                            {#if row.kind === 'task'}
                              <Badge variant="outline" size="sm">{t('schema.notes.task')}</Badge>
                            {/if}
                          </div>
                          <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(row.note.created_at)}</span>
                        </div>
                        <p class="whitespace-pre-wrap break-words text-xs text-foreground">{row.note.body}</p>
                        {#if row.note.assignee_id || row.note.due_at}
                          <div class="text-[10px] text-muted-foreground flex flex-wrap gap-2">
                            {#if row.note.assignee_id}<span>@{row.note.assignee_id}</span>{/if}
                            {#if row.note.due_at}<span class="font-mono">{row.note.due_at.slice(0, 10)}</span>{/if}
                          </div>
                        {/if}
                      </div>
                    {:else if row.kind === 'comm'}
                      <div class="rounded-lg border border-border bg-background/50 p-2.5 space-y-1 text-xs">
                        <div class="flex items-center justify-between gap-2">
                          <div class="flex items-center gap-1.5 min-w-0">
                            {#if row.comm.direction === 'inbound'}
                              <Badge variant="outline" size="sm">← {t('schema.comms.inbound')}</Badge>
                            {:else if row.comm.direction === 'outbound'}
                              <Badge variant="outline" size="sm">→ {t('schema.comms.outbound')}</Badge>
                            {/if}
                            <Badge variant="outline" size="sm">{row.comm.channel}</Badge>
                            <Badge variant={commStatusVariant(row.comm.status)} size="sm">{row.comm.status}</Badge>
                          </div>
                          <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(row.comm.timestamp)}</span>
                        </div>
                        <div class="text-[11px] text-muted-foreground truncate">
                          {row.comm.recipient_masked}
                          {#if row.comm.subject || row.comm.template_key}
                            <span> · {row.comm.subject || row.comm.template_key}</span>
                          {/if}
                        </div>
                        {#if row.comm.snippet}
                          <p class="text-[11px] text-foreground/90 whitespace-pre-wrap break-words">{row.comm.snippet}</p>
                        {/if}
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
    {/if}
  </div>
{/if}
