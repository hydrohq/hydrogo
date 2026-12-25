<script lang="ts">
  import { untrack } from 'svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import type { ApiResponse, CalendarView, Collection, ContentItem } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import CalendarQuickModal from './CalendarQuickModal.svelte';
  import {
    calendarEventTitle,
    calendarRange,
    dayKey,
    makeIdempotencyKey,
    moveEventToDay,
    stepAnchor,
    type CalendarSpan,
  } from './calendar';
  import { applyTabFilter } from './views';
  import { humanizeOptionLabel } from './aggregateQuery';

  interface Props {
    collection: Collection;
    endpoint: string;
    tabFilter?: string | null;
    fieldFilters?: Record<string, string>;
    onOpenRecord: (id: string) => void;
    onChanged?: () => void;
  }

  let { collection, endpoint, tabFilter = null, fieldFilters = {}, onOpenRecord, onChanged }: Props = $props();

  const calendar = $derived(collection.views?.calendar as CalendarView);
  let span = $state<CalendarSpan>('week');
  let layoutMode = $state<'grid' | 'lanes'>('grid');
  let anchor = $state<Date>(new Date());
  let resourceFilter = $state('');
  let statusFilter = $state('');
  let items = $state<ContentItem[]>([]);
  let loading = $state(true);
  let gridError = $state<string | null>(null);
  let draggedId = $state<string | null>(null);
  let dragOverKey = $state<string | null>(null);
  let movingId = $state<string | null>(null);
  let quickModalOpen = $state(false);
  let quickDay = $state('');
  let quickResource = $state('');

  const range = $derived(calendarRange(anchor, span));

  const statusFieldId = $derived.by(() => {
    if (collection.state_machine?.field) return collection.state_machine.field;
    const f = (collection.fields ?? []).find((x) => (x.id || x.name) === 'status' && x.kind === 'select');
    return f ? (f.id || f.name || '') : '';
  });

  const statusFieldDef = $derived(
    statusFieldId ? (collection.fields ?? []).find((x) => (x.id || x.name) === statusFieldId) : undefined,
  );
  const statusOptions = $derived.by(() => {
    if (!statusFieldId) return [] as string[];
    const f = statusFieldDef;
    if (f?.options?.length) {
      return f.options.map((o) => (typeof o === 'string' ? o : String(o.value)));
    }
    const vals = new Set<string>();
    for (const it of items) {
      const v = it[statusFieldId];
      if (v !== undefined && v !== null && v !== '') vals.add(String(v));
    }
    return Array.from(vals).sort();
  });

  const statusCounts = $derived.by(() => {
    const counts: Record<string, number> = { all: items.length };
    if (!statusFieldId) return counts;
    for (const it of items) {
      const v = String(it[statusFieldId] ?? '');
      if (v) counts[v] = (counts[v] ?? 0) + 1;
    }
    return counts;
  });

  const filteredItems = $derived.by(() => {
    if (!statusFilter || !statusFieldId) return items;
    return items.filter((it) => String(it[statusFieldId] ?? '') === statusFilter);
  });

  const resourceOptions = $derived.by(() => {
    if (!calendar?.resource_field) return [] as string[];
    const f = (collection.fields ?? []).find((x) => (x.id || x.name) === calendar.resource_field);
    if (f?.options?.length) {
      return f.options.map((o) => (typeof o === 'string' ? o : String(o.value)));
    }
    const vals = new Set<string>();
    for (const it of items) {
      const v = it[calendar.resource_field];
      if (v !== undefined && v !== null && v !== '') vals.add(String(v));
    }
    return Array.from(vals).sort();
  });

  const hasLanes = $derived(Boolean(calendar?.resource_field && resourceOptions.length > 0));
  const laneRows = $derived.by(() => {
    if (!hasLanes || !calendar?.resource_field) return [] as Array<{ id: string; label: string }>;
    const base = resourceFilter ? [resourceFilter] : resourceOptions;
    const rows = base.map((r) => ({ id: r, label: r }));
    const hasUnassigned = filteredItems.some((it) => !it[calendar.resource_field!]);
    if (!resourceFilter && hasUnassigned) {
      rows.push({ id: '', label: t('schema.calendar.unassigned') });
    }
    return rows;
  });

  let lastKey = '';

  async function loadEvents() {
    if (!endpoint || !calendar) return;
    loading = true;
    const { from, to } = range;
    const params: Record<string, string | number> = {
      from: from.toISOString(),
      to: to.toISOString(),
      limit: 200,
    };
    if (resourceFilter && calendar.resource_field) {
      params.resource = resourceFilter;
    }
    for (const [key, value] of Object.entries(fieldFilters)) {
      if (value !== '') params[`filter[${key}]`] = value;
    }
    applyTabFilter(params, tabFilter);
    lastKey = `${endpoint}|${params.from}|${params.to}|${resourceFilter}|${tabFilter ?? ''}|${JSON.stringify(fieldFilters)}`;
    try {
      const res = await api.get<ApiResponse<ContentItem[]>>(`${endpoint}/calendar`, { params });
      items = Array.isArray(res?.data) ? res.data : [];
    } catch (err) {
      items = [];
      if (err instanceof ApiClientError) {
        gridError = err.requestId ? `${err.message} (${t('schema.requestId')}: ${err.requestId})` : err.message;
      }
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    const k = `${endpoint}|${range.from.toISOString()}|${range.to.toISOString()}|${resourceFilter}|${tabFilter ?? ''}|${JSON.stringify(fieldFilters)}`;
    if (endpoint && calendar && k !== lastKey) {
      untrack(() => { void loadEvents(); });
    }
  });

  function eventsForDay(day: Date, laneResource?: string): ContentItem[] {
    if (!calendar) return [];
    const target = dayKey(day);
    return filteredItems.filter((it) => {
      const raw = it[calendar.starts_at];
      if (!raw || String(raw).slice(0, 10) !== target) return false;
      if (laneResource !== undefined && calendar.resource_field) {
        return String(it[calendar.resource_field] ?? '') === laneResource;
      }
      return true;
    });
  }

  function openQuickAdd(day: string, lane = '') {
    quickDay = day;
    quickResource = lane || resourceFilter;
    quickModalOpen = true;
  }

  async function handleDropOnDay(item: ContentItem, targetDay: string, targetResource?: string) {
    if (!calendar) return;
    const shifted = moveEventToDay(item, calendar, targetDay);
    if (!shifted) return;

    const id = String(item.id);
    const prevStart = item[calendar.starts_at];
    const prevEnd = item[calendar.ends_at];
    const resField = calendar.resource_field;
    const prevRes = resField ? item[resField] : undefined;
    const nextRes = resField && targetResource !== undefined ? targetResource : prevRes;

    const dayChanged = String(prevStart).slice(0, 10) !== targetDay;
    const resChanged = Boolean(resField && targetResource !== undefined && String(prevRes ?? '') !== targetResource);
    if (!dayChanged && !resChanged) return;

    gridError = null;
    movingId = id;
    items = items.map((it) => {
      if (String(it.id) !== id) return it;
      const updated: ContentItem = { ...it, [calendar.starts_at]: shifted.startsAt, [calendar.ends_at]: shifted.endsAt };
      if (resField && targetResource !== undefined) updated[resField] = nextRes;
      return updated;
    });

    const payload: Record<string, unknown> = {
      version: Number(item.version) || 0,
      [calendar.starts_at]: shifted.startsAt,
      [calendar.ends_at]: shifted.endsAt,
    };
    if (resField && nextRes !== undefined) {
      payload[resField] = nextRes;
    }

    try {
      await api.put<ApiResponse<ContentItem>>(
        `${endpoint}/${encodeURIComponent(id)}`,
        payload,
        { headers: { 'Idempotency-Key': makeIdempotencyKey() } }
      );
      await loadEvents();
      onChanged?.();
    } catch (err) {
      items = items.map((it) => {
        if (String(it.id) !== id) return it;
        const reverted: ContentItem = { ...it, [calendar.starts_at]: prevStart, [calendar.ends_at]: prevEnd };
        if (resField) reverted[resField] = prevRes;
        return reverted;
      });
      if (err instanceof ApiClientError) {
        const prefix = err.status === 409 ? t('schema.calendar.conflict') : err.message;
        gridError = err.requestId ? `${prefix} (${t('schema.requestId')}: ${err.requestId})` : prefix;
      } else {
        gridError = t('schema.calendar.rescheduleFailed');
      }
    } finally {
      movingId = null;
      draggedId = null;
      dragOverKey = null;
    }
  }
</script>

<div class="flex flex-col gap-3">
  <div class="flex flex-wrap items-center justify-between gap-2">
    <div class="flex items-center gap-1.5">
      <button type="button" onclick={() => { anchor = stepAnchor(anchor, span, -1); }} class="h-8 px-3 rounded-full border border-border/80 bg-card hover:bg-accent text-xs font-medium shadow-2xs cursor-pointer transition-all">{t('schema.calendar.prev')}</button>
      <button type="button" onclick={() => { anchor = new Date(); }} class="h-8 px-3 rounded-full border border-border/80 bg-card hover:bg-accent text-xs font-medium shadow-2xs cursor-pointer transition-all">{t('schema.calendar.today')}</button>
      <button type="button" onclick={() => { anchor = stepAnchor(anchor, span, 1); }} class="h-8 px-3 rounded-full border border-border/80 bg-card hover:bg-accent text-xs font-medium shadow-2xs cursor-pointer transition-all">{t('schema.calendar.next')}</button>
      <span class="ml-2 text-xs font-mono text-muted-foreground">
        {dayKey(range.from)} → {dayKey(new Date(range.to.getTime() - 86400_000))}
      </span>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      {#if hasLanes}
        <select aria-label={t('schema.calendar.resource')} bind:value={resourceFilter} class="h-8 rounded-full border border-border/80 bg-card px-3 text-xs text-foreground shadow-2xs">
          <option value="">{t('schema.calendar.allResources')}</option>
          {#each resourceOptions as resOpt (resOpt)}
            <option value={resOpt}>{resOpt}</option>
          {/each}
        </select>

        <div class="inline-flex h-8 items-center rounded-full border border-border/80 bg-muted/50 p-0.5 text-muted-foreground">
          <button
            type="button"
            aria-pressed={layoutMode === 'grid'}
            onclick={() => { layoutMode = 'grid'; }}
            class="h-7 px-3 rounded-full text-xs font-medium cursor-pointer transition-all {layoutMode === 'grid' ? 'bg-card text-foreground shadow-2xs' : 'hover:text-foreground'}"
          >{t('schema.calendar.viewGrid')}</button>
          <button
            type="button"
            aria-pressed={layoutMode === 'lanes'}
            onclick={() => { layoutMode = 'lanes'; if (span === 'month') span = 'week'; }}
            class="h-7 px-3 rounded-full text-xs font-medium cursor-pointer transition-all {layoutMode === 'lanes' ? 'bg-card text-foreground shadow-2xs' : 'hover:text-foreground'}"
          >{t('schema.calendar.viewLanes')}</button>
        </div>
      {/if}

      <div class="inline-flex h-8 items-center rounded-full border border-border/80 bg-muted/50 p-0.5 text-muted-foreground">
        {#each (['day', 'week', 'month'] as const) as mode}
          <button
            type="button"
            onclick={() => { span = mode; if (mode === 'month' && layoutMode === 'lanes') layoutMode = 'grid'; }}
            class="h-7 px-3 rounded-full text-xs font-medium cursor-pointer transition-all {span === mode ? 'bg-card text-foreground shadow-2xs' : 'hover:text-foreground'}"
          >{t(`schema.calendar.${mode}`)}</button>
        {/each}
      </div>

      <button type="button" onclick={() => openQuickAdd(dayKey(anchor))} class="h-8 px-3.5 rounded-full bg-foreground text-background text-xs font-medium shadow-xs hover:opacity-90 cursor-pointer transition-opacity">+ {t('schema.calendar.newEvent')}</button>
    </div>
  </div>

  {#if statusOptions.length > 0 && items.length > 0}
    <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label={t('schema.calendar.statusFilter')}>
      <button
        type="button"
        aria-pressed={statusFilter === ''}
        onclick={() => { statusFilter = ''; }}
        class="inline-flex h-6 items-center gap-1 rounded-full border px-2.5 text-[11px] font-medium cursor-pointer transition-colors {statusFilter === '' ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-background text-muted-foreground hover:text-foreground'}"
      >
        <span>{t('schema.calendar.allStatuses')}</span>
        <span class="tabular-nums opacity-75">{statusCounts.all ?? 0}</span>
      </button>
      {#each statusOptions as opt (opt)}
        <button
          type="button"
          aria-pressed={statusFilter === opt}
          onclick={() => { statusFilter = opt; }}
          class="inline-flex h-6 items-center gap-1 rounded-full border px-2.5 text-[11px] font-medium cursor-pointer transition-colors {statusFilter === opt ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-background text-muted-foreground hover:text-foreground'}"
        >
          <span>{humanizeOptionLabel(opt, statusFieldDef?.options)}</span>
          <span class="tabular-nums opacity-75">{statusCounts[opt] ?? 0}</span>
        </button>
      {/each}
    </div>
  {/if}

  {#if gridError}
    <div role="alert" data-calendar-error="true" class="flex items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
      <span>{gridError}</span>
      <button type="button" class="text-xs font-medium cursor-pointer" onclick={() => { gridError = null; }}>×</button>
    </div>
  {/if}

  {#if loading}
    <div class="p-10 text-center text-xs text-muted-foreground">...</div>
  {:else if layoutMode === 'lanes' && hasLanes}
    <div class="hydro-card overflow-x-auto rounded-2xl border border-border/80 bg-card">
      <table class="w-full min-w-[680px] border-collapse text-xs">
        <thead>
          <tr class="border-b border-border bg-muted/40">
            <th class="sticky left-0 z-10 w-36 border-r border-border bg-card px-3 py-2 text-left text-[11px] font-semibold text-muted-foreground">{t('schema.calendar.resource')}</th>
            {#each range.days as day (dayKey(day))}
              <th class="border-r border-border/60 px-2.5 py-2 text-left text-[11px] font-mono font-medium text-muted-foreground last:border-r-0">{dayKey(day)}</th>
            {/each}
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          {#each laneRows as lane (lane.id || '__unassigned__')}
            <tr>
              <th scope="row" class="sticky left-0 z-10 border-r border-border bg-card px-3 py-2.5 text-left text-xs font-medium text-foreground align-top">{lane.label}</th>
              {#each range.days as day (dayKey(day))}
                {@const key = dayKey(day)}
                {@const cellKey = `${lane.id}|${key}`}
                {@const laneEvents = eventsForDay(day, lane.id)}
                <td
                  data-calendar-lane={lane.id}
                  data-calendar-day={key}
                  ondragover={(e) => { e.preventDefault(); dragOverKey = cellKey; }}
                  ondragleave={() => { if (dragOverKey === cellKey) dragOverKey = null; }}
                  ondrop={(e) => {
                    e.preventDefault();
                    dragOverKey = null;
                    const id = draggedId || e.dataTransfer?.getData('text/plain');
                    const found = items.find((it) => String(it.id) === id);
                    if (found) void handleDropOnDay(found, key, lane.id);
                  }}
                  class="border-r border-border/60 p-1.5 align-top min-w-[120px] last:border-r-0 transition-colors {dragOverKey === cellKey ? 'bg-primary/10' : 'bg-background/30'}"
                >
                  <div class="space-y-1 min-h-[54px]">
                    {#each laneEvents as ev (ev.id)}
                      {@const id = String(ev.id)}
                      <div
                        role="listitem"
                        draggable={movingId !== id}
                        data-calendar-event={id}
                        ondragstart={(e) => {
                          draggedId = id;
                          e.dataTransfer?.setData('text/plain', id);
                        }}
                        class="rounded-lg border border-border/80 border-l-2 border-l-blue-500 bg-card p-2 text-[11px] shadow-2xs hover:border-primary/50 transition-all {movingId === id ? 'opacity-60' : ''}"
                      >
                        <button type="button" onclick={() => onOpenRecord(id)} class="w-full text-left font-medium text-foreground truncate cursor-pointer">
                          {calendarEventTitle(ev, calendar, collection)}
                        </button>
                        <div class="text-[10px] font-mono text-muted-foreground">
                          {String(ev[calendar.starts_at] ?? '').slice(11, 16)}–{String(ev[calendar.ends_at] ?? '').slice(11, 16)}
                        </div>
                      </div>
                    {/each}
                    <button
                      type="button"
                      aria-label={`${t('schema.calendar.newEvent')} ${lane.label} ${key}`}
                      onclick={() => openQuickAdd(key, lane.id)}
                      class="w-full rounded py-0.5 text-[10px] text-muted-foreground/60 hover:bg-accent hover:text-foreground cursor-pointer"
                    >+</button>
                  </div>
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <div class="grid gap-2 {span === 'day' ? 'grid-cols-1' : 'grid-cols-1 sm:grid-cols-2 lg:grid-cols-7'}">
      {#each range.days as day (dayKey(day))}
        {@const key = dayKey(day)}
        {@const dayEvents = eventsForDay(day)}
        <div
          data-calendar-day={key}
          role="region"
          aria-label={key}
          ondragover={(e) => { e.preventDefault(); dragOverKey = key; }}
          ondragleave={() => { if (dragOverKey === key) dragOverKey = null; }}
          ondrop={(e) => {
            e.preventDefault();
            dragOverKey = null;
            const id = draggedId || e.dataTransfer?.getData('text/plain');
            const found = items.find((it) => String(it.id) === id);
            if (found) void handleDropOnDay(found, key);
          }}
          class="flex flex-col gap-1.5 rounded-lg border p-2.5 min-h-[120px] transition-colors {dragOverKey === key ? 'border-primary bg-primary/5' : 'border-border bg-muted/20'}"
        >
          <div class="flex items-center justify-between gap-1 border-b border-border/60 pb-1">
            <span class="text-[11px] font-mono font-medium text-muted-foreground">{key}</span>
            <button type="button" aria-label={`${t('schema.calendar.newEvent')} ${key}`} onclick={() => openQuickAdd(key)} class="text-xs text-muted-foreground hover:text-foreground px-1 cursor-pointer">+</button>
          </div>

          <div class="flex flex-col gap-1.5" role="list">
            {#each dayEvents as ev (ev.id)}
              {@const id = String(ev.id)}
              <div
                role="listitem"
                draggable={movingId !== id}
                data-calendar-event={id}
                ondragstart={(e) => {
                  draggedId = id;
                  e.dataTransfer?.setData('text/plain', id);
                }}
                class="rounded border border-border bg-card p-2 text-xs shadow-xs hover:border-primary/50 {movingId === id ? 'opacity-60' : ''}"
              >
                <button type="button" onclick={() => onOpenRecord(id)} class="w-full text-left font-medium text-foreground truncate cursor-pointer">
                  {calendarEventTitle(ev, calendar, collection)}
                </button>
                <div class="mt-0.5 text-[10px] font-mono text-muted-foreground truncate">
                  {String(ev[calendar.starts_at] ?? '').slice(11, 16)}–{String(ev[calendar.ends_at] ?? '').slice(11, 16)}
                  {#if calendar.resource_field && ev[calendar.resource_field]}
                    · {String(ev[calendar.resource_field])}
                  {/if}
                </div>
              </div>
            {/each}
          </div>
        </div>
      {/each}
    </div>
  {/if}
</div>

<CalendarQuickModal
  bind:open={quickModalOpen}
  {collection}
  {calendar}
  {endpoint}
  initialDay={quickDay}
  initialResource={quickResource}
  onclose={() => { quickModalOpen = false; }}
  oncreated={() => {
    void loadEvents();
    onChanged?.();
  }}
/>
