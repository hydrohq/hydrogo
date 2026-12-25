<script lang="ts">
  import { onMount } from 'svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import { collectionLabel } from '$lib/i18n/labels';
  import { auth } from '$lib/stores/auth.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { router } from '$lib/router.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import type { RecordNoteItem } from '$lib/schema/RecordNotesTab.svelte';

  interface ApprovalSummary {
    id: string;
    workflow_id?: string;
    collection?: string;
    record_id?: string;
    title?: string;
    status: string;
    created_at?: string;
  }

  interface AuditSummary {
    id: string;
    action: string;
    actor?: string;
    target?: string;
    at?: string;
    created_at?: string;
  }

  interface TaskMeta {
    open_count?: number;
    overdue_count?: number;
    due_today_count?: number;
    due_week_count?: number;
    completed_7d_count?: number;
  }

  let tasks = $state<RecordNoteItem[]>([]);
  let taskMeta = $state<TaskMeta>({});
  let approvals = $state<ApprovalSummary[]>([]);
  let recentAudit = $state<AuditSummary[]>([]);
  let loading = $state(true);
  let error = $state<string | null>(null);
  let showCompleted = $state(false);
  let togglingId = $state<string | null>(null);

  const hasWorkflows = $derived(schema.modules?.workflows === true);
  const isAdmin = $derived(auth.user?.role === 'admin');

  function dueBucket(task: RecordNoteItem): 'completed' | 'overdue' | 'today' | 'week' | 'later' {
    if (task.completed_at) return 'completed';
    if (!task.due_at) return 'later';
    const dt = new Date(task.due_at);
    if (Number.isNaN(dt.getTime())) return 'later';
    const now = new Date();
    const startToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    const startTomorrow = startToday + 86_400_000;
    const endWeek = startToday + 7 * 86_400_000;
    const ms = dt.getTime();
    if (ms < startToday) return 'overdue';
    if (ms < startTomorrow) return 'today';
    if (ms < endWeek) return 'week';
    return 'later';
  }

  const groupedTasks = $derived.by(() => {
    const groups: Record<'overdue' | 'today' | 'week' | 'later' | 'completed', RecordNoteItem[]> = {
      overdue: [],
      today: [],
      week: [],
      later: [],
      completed: [],
    };
    for (const item of tasks) {
      const b = dueBucket(item);
      if (b === 'completed' && !showCompleted) continue;
      groups[b].push(item);
    }
    return [
      { key: 'overdue' as const, label: t('myWeek.group.overdue'), tone: 'destructive' as const, items: groups.overdue },
      { key: 'today' as const, label: t('myWeek.group.today'), tone: 'default' as const, items: groups.today },
      { key: 'week' as const, label: t('myWeek.group.week'), tone: 'secondary' as const, items: groups.week },
      { key: 'later' as const, label: t('myWeek.group.later'), tone: 'outline' as const, items: groups.later },
      { key: 'completed' as const, label: t('myWeek.group.completed'), tone: 'outline' as const, items: groups.completed },
    ].filter((g) => g.items.length > 0);
  });

  const overdueCount = $derived(
    taskMeta.overdue_count ?? tasks.filter((x) => dueBucket(x) === 'overdue').length
  );
  const dueWeekCount = $derived(
    taskMeta.due_week_count ?? tasks.filter((x) => {
      const b = dueBucket(x);
      return b === 'today' || b === 'week';
    }).length
  );
  const completedCount = $derived(
    taskMeta.completed_7d_count ?? tasks.filter((x) => Boolean(x.completed_at)).length
  );

  function colTitle(id: string): string {
    const col = schema.getCollection(id);
    return collectionLabel(id, col?.plural || col?.label || id, col?.labels);
  }

  async function loadData() {
    loading = true;
    error = null;
    try {
      const jobs: Promise<void>[] = [
        api
          .get<{ data: RecordNoteItem[]; metadata?: TaskMeta }>('/api/v1/admin/my-tasks', {
            params: { include_completed: 'true', limit: 100 },
          })
          .then((res) => {
            tasks = Array.isArray(res?.data) ? res.data : [];
            taskMeta = res?.metadata ?? {};
          }),
      ];

      if (hasWorkflows) {
        jobs.push(
          api
            .get<{ data?: { approvals?: ApprovalSummary[] } | ApprovalSummary[] }>('/api/v1/admin/approvals', {
              params: { status: 'pending', limit: 20 },
            })
            .then((res) => {
              const raw = res?.data;
              approvals = Array.isArray(raw)
                ? raw
                : Array.isArray(raw?.approvals)
                  ? raw.approvals
                  : [];
            })
            .catch(() => { approvals = []; })
        );
      }

      if (isAdmin) {
        jobs.push(
          api
            .get<{ data?: { entries?: AuditSummary[]; logs?: AuditSummary[] } | AuditSummary[] }>('/api/v1/admin/audit', {
              params: { limit: 10 },
            })
            .then((res) => {
              const raw = res?.data;
              if (Array.isArray(raw)) recentAudit = raw;
              else if (Array.isArray(raw?.entries)) recentAudit = raw.entries;
              else if (Array.isArray(raw?.logs)) recentAudit = raw.logs;
              else recentAudit = [];
            })
            .catch(() => { recentAudit = []; })
        );
      }

      await Promise.all(jobs);
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('myWeek.errLoad');
    } finally {
      loading = false;
    }
  }

  async function toggleTask(item: RecordNoteItem) {
    const nextCompleted = !item.completed_at;
    const prev = tasks;
    togglingId = item.id;
    error = null;
    tasks = tasks.map((x) =>
      x.id === item.id ? { ...x, completed_at: nextCompleted ? new Date().toISOString() : undefined } : x
    );
    try {
      await api.patch(
        `/api/v1/admin/content/${encodeURIComponent(item.collection_id)}/${encodeURIComponent(item.record_id)}/notes/${encodeURIComponent(item.id)}`,
        { completed: nextCompleted }
      );
      await loadData();
    } catch (err) {
      tasks = prev;
      error = err instanceof ApiClientError ? err.message : t('schema.notes.errUpdate');
    } finally {
      togglingId = null;
    }
  }

  onMount(() => {
    void loadData();
  });
</script>

<div class="space-y-6">
  <div class="flex flex-wrap items-end justify-between gap-3">
    <div class="space-y-1">
      <h1 class="text-xl font-semibold tracking-tight text-foreground">{t('myWeek.title')}</h1>
      <p class="text-xs text-muted-foreground">{t('myWeek.subtitle')}</p>
    </div>
    <label class="inline-flex items-center gap-2 text-xs text-muted-foreground cursor-pointer select-none">
      <input
        type="checkbox"
        bind:checked={showCompleted}
        class="size-3.5 rounded border-input accent-primary cursor-pointer"
      />
      <span>{t('myWeek.showCompleted')}</span>
    </label>
  </div>

  {#if error}
    <div role="alert" class="rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
      {error}
    </div>
  {/if}

  <div class="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
    <div class="hydro-card rounded-2xl border border-border/80 bg-card p-5">
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs font-medium text-muted-foreground">{t('myWeek.kpi.overdue')}</span>
        <span class="size-2 rounded-full bg-rose-500"></span>
      </div>
      <div class="mt-2.5 text-[28px] font-semibold leading-none tabular-nums {overdueCount > 0 ? 'text-rose-600 dark:text-rose-400' : 'text-foreground'}">
        {overdueCount}
      </div>
    </div>
    <div class="hydro-card rounded-2xl border border-border/80 bg-card p-5">
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs font-medium text-muted-foreground">{t('myWeek.kpi.dueWeek')}</span>
        <span class="size-2 rounded-full bg-amber-500"></span>
      </div>
      <div class="mt-2.5 text-[28px] font-semibold leading-none tabular-nums text-foreground">{dueWeekCount}</div>
    </div>
    <div class="hydro-card rounded-2xl border border-border/80 bg-card p-5">
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs font-medium text-muted-foreground">{t('myWeek.kpi.approvals')}</span>
        <span class="size-2 rounded-full bg-indigo-500"></span>
      </div>
      <div class="mt-2.5 text-[28px] font-semibold leading-none tabular-nums text-foreground">{approvals.length}</div>
    </div>
    <div class="hydro-card rounded-2xl border border-border/80 bg-card p-5">
      <div class="flex items-center justify-between gap-2">
        <span class="text-xs font-medium text-muted-foreground">{t('myWeek.kpi.completed')}</span>
        <span class="size-2 rounded-full bg-emerald-500"></span>
      </div>
      <div class="mt-2.5 text-[28px] font-semibold leading-none tabular-nums text-foreground">{completedCount}</div>
    </div>
  </div>

  <div class="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
    <section class="hydro-card lg:col-span-8 rounded-2xl border border-border/80 bg-card">
      <div class="flex items-center justify-between border-b border-border/70 px-5 py-3.5">
        <h2 class="text-xs font-semibold text-foreground">{t('myWeek.tasksTitle')}</h2>
        <span class="rounded-full bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground tabular-nums">{tasks.length}</span>
      </div>

      <div class="p-4 sm:p-5">
        {#if loading}
          <div class="py-8 text-center text-xs text-muted-foreground">{t('myWeek.loading')}</div>
        {:else if groupedTasks.length === 0}
          <div class="rounded-xl border border-dashed border-border py-10 text-center space-y-1">
            <div class="text-xs font-medium text-foreground">{t('myWeek.emptyTitle')}</div>
            <div class="text-[11px] text-muted-foreground">{t('myWeek.emptyDesc')}</div>
          </div>
        {:else}
          <div class="space-y-5">
            {#each groupedTasks as group (group.key)}
              <div class="space-y-2.5">
                <div class="flex items-center gap-2">
                  <Badge variant={group.tone} size="sm">{group.label}</Badge>
                  <span class="text-[11px] text-muted-foreground tabular-nums">{group.items.length}</span>
                </div>
                <div class="space-y-2">
                  {#each group.items as item (item.id)}
                    <div class="flex items-start gap-3 rounded-xl border p-3.5 text-xs transition-all hover:shadow-2xs {group.key === 'overdue' ? 'border-rose-500/20 bg-rose-500/[0.04]' : item.completed_at ? 'border-emerald-500/15 bg-emerald-500/[0.03]' : 'border-border/75 bg-background/60 hover:border-foreground/15'}">
                      <input
                        type="checkbox"
                        checked={Boolean(item.completed_at)}
                        disabled={togglingId === item.id}
                        aria-label={t('schema.notes.completeTask')}
                        onchange={() => toggleTask(item)}
                        class="mt-0.5 size-4 shrink-0 rounded border-input accent-primary cursor-pointer"
                      />
                      <div class="min-w-0 flex-1 space-y-1.5">
                        <p class="whitespace-pre-wrap break-words leading-relaxed {item.completed_at ? 'line-through text-muted-foreground' : 'text-foreground'}">
                          {item.body}
                        </p>
                        <div class="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
                          <span class="inline-flex items-center rounded-full border border-border/80 bg-card px-2 py-0.5 text-[10px] font-medium text-foreground">{colTitle(item.collection_id)}</span>
                          {#if item.due_at}
                            <span class="font-mono tabular-nums {group.key === 'overdue' ? 'text-rose-600 dark:text-rose-400 font-medium' : ''}">
                              {item.due_at.slice(0, 10)}
                            </span>
                          {/if}
                          {#if item.author_actor}
                            <span>{item.author_actor}</span>
                          {/if}
                        </div>
                      </div>
                      <button
                        type="button"
                        onclick={() => router.navigate(`/content/${item.collection_id}/${item.record_id}`)}
                        class="shrink-0 h-7 px-3 rounded-full border border-border/80 bg-card hover:bg-accent text-[11px] font-medium text-foreground shadow-2xs cursor-pointer transition-all"
                      >
                        {t('myWeek.openRecord')} →
                      </button>
                    </div>
                  {/each}
                </div>
              </div>
            {/each}
          </div>
        {/if}
      </div>
    </section>

    <aside class="lg:col-span-4 space-y-4">
      {#if hasWorkflows}
        <section class="hydro-card rounded-2xl border border-border/80 bg-card">
          <div class="flex items-center justify-between border-b border-border/70 px-5 py-3.5">
            <h2 class="text-xs font-semibold text-foreground">{t('myWeek.approvalsTitle')}</h2>
            <button
              type="button"
              onclick={() => router.navigate('/approvals')}
              class="text-[11px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
            >
              {t('myWeek.viewAll')} →
            </button>
          </div>
          <div class="p-4">
            {#if approvals.length === 0}
              <div class="text-xs text-muted-foreground">{t('myWeek.noApprovals')}</div>
            {:else}
              <div class="space-y-2">
                {#each approvals.slice(0, 6) as app (app.id)}
                  <button
                    type="button"
                    onclick={() => router.navigate('/approvals')}
                    class="w-full rounded-lg border border-border bg-background/40 p-2.5 text-left text-xs hover:bg-accent/50 transition-colors cursor-pointer space-y-0.5"
                  >
                    <div class="font-medium text-foreground truncate">{app.title || app.workflow_id || app.id}</div>
                    <div class="text-[11px] text-muted-foreground truncate">
                      {app.collection ? `${colTitle(app.collection)} · ` : ''}{app.record_id || app.status}
                    </div>
                  </button>
                {/each}
              </div>
            {/if}
          </div>
        </section>
      {/if}

      {#if isAdmin}
        <section class="hydro-card rounded-2xl border border-border/80 bg-card">
          <div class="flex items-center justify-between border-b border-border/70 px-5 py-3.5">
            <h2 class="text-xs font-semibold text-foreground">{t('myWeek.activityTitle')}</h2>
            <button
              type="button"
              onclick={() => router.navigate('/audit')}
              class="text-[11px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
            >
              {t('myWeek.viewAll')} →
            </button>
          </div>
          <div class="p-4">
            {#if recentAudit.length === 0}
              <div class="text-xs text-muted-foreground">{t('myWeek.noActivity')}</div>
            {:else}
              <div class="space-y-2.5">
                {#each recentAudit.slice(0, 6) as entry (entry.id)}
                  <div class="border-l-2 border-border pl-2.5 text-xs space-y-0.5">
                    <div class="font-medium text-foreground truncate">{entry.action}</div>
                    <div class="text-[11px] text-muted-foreground truncate">
                      {entry.target || '—'}{entry.actor ? ` · ${entry.actor}` : ''}
                    </div>
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        </section>
      {/if}
    </aside>
  </div>
</div>
