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
  let anchor = $state<Date>(new Date());
  let resourceFilter = $state('');
  let items = $state<ContentItem[]>([]);
  let loading = $state(true);
  let gridError = $state<string | null>(null);
  let draggedId = $state<string | null>(null);
  let dragOverDay = $state<string | null>(null);
  let movingId = $state<string | null>(null);
  let quickModalOpen = $state(false);
  let quickDay = $state('');

  const range = $derived(calendarRange(anchor, span));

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

  function eventsForDay(day: Date): ContentItem[] {
    if (!calendar) return [];
    const target = dayKey(day);
    return items.filter((it) => {
      const raw = it[calendar.starts_at];
      return raw ? String(raw).slice(0, 10) === target : false;
    });
  }

  async function handleDropOnDay(item: ContentItem, targetDay: string) {
    if (!calendar) return;
    const shifted = moveEventToDay(item, calendar, targetDay);
    if (!shifted) return;

    const id = String(item.id);
    const prevStart = item[calendar.starts_at];
    const prevEnd = item[calendar.ends_at];
    if (String(prevStart).slice(0, 10) === targetDay) return;

    gridError = null;
    movingId = id;
    items = items.map((it) =>
      String(it.id) === id
        ? { ...it, [calendar.starts_at]: shifted.startsAt, [calendar.ends_at]: shifted.endsAt }
        : it
    );

    const payload: Record<string, unknown> = {
      version: Number(item.version) || 0,
      [calendar.starts_at]: shifted.startsAt,
      [calendar.ends_at]: shifted.endsAt,
    };
    if (calendar.resource_field && item[calendar.resource_field] !== undefined) {
      payload[calendar.resource_field] = item[calendar.resource_field];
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
      items = items.map((it) =>
        String(it.id) === id
          ? { ...it, [calendar.starts_at]: prevStart, [calendar.ends_at]: prevEnd }
          : it
      );
      if (err instanceof ApiClientError) {
        const prefix = err.status === 409 ? t('schema.calendar.conflict') : err.message;
        gridError = err.requestId ? `${prefix} (${t('schema.requestId')}: ${err.requestId})` : prefix;
      } else {
        gridError = t('schema.calendar.rescheduleFailed');
      }
    } finally {
      movingId = null;
      draggedId = null;
      dragOverDay = null;
    }
  }
</script>

<div class="flex flex-col gap-3">
  <div class="flex flex-wrap items-center justify-between gap-2">
    <div class="flex items-center gap-1.5">
      <button
        type="button"
        onclick={() => { anchor = stepAnchor(anchor, span, -1); }}
        class="h-8 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
      >{t('schema.calendar.prev')}</button>
      <button
        type="button"
        onclick={() => { anchor = new Date(); }}
        class="h-8 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
      >{t('schema.calendar.today')}</button>
      <button
        type="button"
        onclick={() => { anchor = stepAnchor(anchor, span, 1); }}
        class="h-8 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
      >{t('schema.calendar.next')}</button>
      <span class="ml-2 text-xs font-mono text-muted-foreground">
        {dayKey(range.from)} → {dayKey(new Date(range.to.getTime() - 86400_000))}
      </span>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      {#if calendar?.resource_field && resourceOptions.length > 0}
        <select
          aria-label={t('schema.calendar.resource')}
          bind:value={resourceFilter}
          class="h-8 rounded-md border border-input bg-background px-2.5 text-xs text-foreground"
        >
          <option value="">{t('schema.calendar.allResources')}</option>
          {#each resourceOptions as resOpt (resOpt)}
            <option value={resOpt}>{resOpt}</option>
          {/each}
        </select>
      {/if}

      <div class="inline-flex h-8 items-center rounded-md border border-input bg-muted p-0.5 text-muted-foreground">
        {#each (['day', 'week', 'month'] as const) as mode}
          <button
            type="button"
            onclick={() => { span = mode; }}
            class="h-7 px-2.5 rounded text-xs font-medium cursor-pointer transition-colors {span === mode ? 'bg-background text-foreground shadow-xs' : 'hover:text-foreground'}"
          >{t(`schema.calendar.${mode}`)}</button>
        {/each}
      </div>

      <button
        type="button"
        onclick={() => { quickDay = dayKey(anchor); quickModalOpen = true; }}
        class="h-8 px-3 rounded-md bg-primary text-primary-foreground text-xs font-medium hover:bg-primary/90 cursor-pointer"
      >+ {t('schema.calendar.newEvent')}</button>
    </div>
  </div>

  {#if gridError}
    <div
      role="alert"
      data-calendar-error="true"
      class="flex items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
    >
      <span>{gridError}</span>
      <button type="button" class="text-xs font-medium cursor-pointer" onclick={() => { gridError = null; }}>×</button>
    </div>
  {/if}

  {#if loading}
    <div class="p-10 text-center text-xs text-muted-foreground">...</div>
  {:else}
    <div class="grid gap-2 {span === 'day' ? 'grid-cols-1' : 'grid-cols-1 sm:grid-cols-2 lg:grid-cols-7'}">
      {#each range.days as day (dayKey(day))}
        {@const key = dayKey(day)}
        {@const dayEvents = eventsForDay(day)}
        <div
          data-calendar-day={key}
          role="region"
          aria-label={key}
          ondragover={(e) => { e.preventDefault(); dragOverDay = key; }}
          ondragleave={() => { if (dragOverDay === key) dragOverDay = null; }}
          ondrop={(e) => {
            e.preventDefault();
            dragOverDay = null;
            const id = draggedId || e.dataTransfer?.getData('text/plain');
            const found = items.find((it) => String(it.id) === id);
            if (found) void handleDropOnDay(found, key);
          }}
          class="flex flex-col gap-1.5 rounded-lg border p-2.5 min-h-[120px] transition-colors {dragOverDay === key ? 'border-primary bg-primary/5' : 'border-border bg-muted/20'}"
        >
          <div class="flex items-center justify-between gap-1 border-b border-border/60 pb-1">
            <span class="text-[11px] font-mono font-medium text-muted-foreground">{key}</span>
            <button
              type="button"
              aria-label={`${t('schema.calendar.newEvent')} ${key}`}
              onclick={() => { quickDay = key; quickModalOpen = true; }}
              class="text-xs text-muted-foreground hover:text-foreground px-1 cursor-pointer"
            >+</button>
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
                <button
                  type="button"
                  onclick={() => onOpenRecord(id)}
                  class="w-full text-left font-medium text-foreground truncate cursor-pointer"
                >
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
  initialResource={resourceFilter}
  onclose={() => { quickModalOpen = false; }}
  oncreated={() => {
    void loadEvents();
    onChanged?.();
  }}
/>
