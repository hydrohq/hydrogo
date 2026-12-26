<script lang="ts">
  import { api } from '$lib/api/client';
  import type { ApiResponse, ContentItem, Field } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { toDateTimeLocalValue } from './format';
  import { MAX_RATING, clampRating } from './semanticFormats';
  import ListCellValue from './ListCellValue.svelte';

  interface Props {
    item: ContentItem;
    field: Field;
    fieldKey: string;
    slugLookup: Record<string, Record<string, string>>;
    editable: boolean;
    editing: boolean;
    saving: boolean;
    onStartEdit: () => void;
    onCommit: (nextValue: unknown, moveDir?: 'next' | 'prev' | 'down' | null) => void;
    onCancel: () => void;
  }

  let {
    item,
    field,
    fieldKey,
    slugLookup,
    editable,
    editing,
    saving,
    onStartEdit,
    onCommit,
    onCancel,
  }: Props = $props();

  let draft = $state('');
  let inputEl = $state<HTMLInputElement | HTMLSelectElement | null>(null);
  let relationOptions = $state<Array<{ value: string; label: string }>>([]);
  let loadingRelations = $state(false);
  let committed = false;

  const isDateTime = $derived(field.kind === 'datetime' || field.widget === 'datetime-local');

  $effect(() => {
    if (!editing) return;
    committed = false;
    const raw = item[fieldKey];
    if (field.kind === 'date' && typeof raw === 'string') {
      draft = raw.slice(0, 10);
    } else if (isDateTime && raw) {
      draft = toDateTimeLocalValue(String(raw));
    } else if (raw === null || raw === undefined) {
      draft = '';
    } else {
      draft = String(raw);
    }
    if (field.kind === 'relation' && field.relation?.collection) {
      void loadRelationOptions(field.relation.collection);
    }
    queueMicrotask(() => {
      if (inputEl) {
        inputEl.focus();
        if (inputEl instanceof HTMLInputElement && inputEl.type !== 'date' && inputEl.type !== 'datetime-local') {
          inputEl.select();
        }
      }
    });
  });

  async function loadRelationOptions(target: string) {
    loadingRelations = true;
    try {
      const targetCol = schema.getCollection(target);
      const endpoint = targetCol?.api_path || `/api/v1/admin/content/${encodeURIComponent(target)}`;
      const titleField = targetCol?.title_field || 'name';
      const res = await api.get<ApiResponse<ContentItem[]>>(endpoint, { params: { limit: 100 } });
      const rows = Array.isArray(res?.data) ? res.data : [];
      relationOptions = rows.map((row) => ({
        value: String(row.id),
        label: String(row[titleField] ?? row.title ?? row.name ?? row.slug ?? row.id),
      }));
    } catch {
      relationOptions = [];
    } finally {
      loadingRelations = false;
    }
  }

  function parseDraftValue(): unknown {
    if (draft === '') return null;
    if (field.kind === 'number') {
      const num = Number(draft);
      return Number.isFinite(num) ? num : draft;
    }
    return draft;
  }

  function commit(moveDir: 'next' | 'prev' | 'down' | null = null) {
    if (committed) return;
    committed = true;
    if (field.kind === 'boolean') {
      onCommit(!item[fieldKey], moveDir);
      return;
    }
    const nextVal = parseDraftValue();
    const curVal = item[fieldKey] === undefined || item[fieldKey] === '' ? null : item[fieldKey];
    const normalizedCur =
      field.kind === 'date' && typeof curVal === 'string'
        ? curVal.slice(0, 10)
        : isDateTime && typeof curVal === 'string'
          ? toDateTimeLocalValue(curVal)
          : curVal;
    if (nextVal === normalizedCur || (nextVal !== null && normalizedCur !== null && String(nextVal) === String(normalizedCur))) {
      onCancel();
      return;
    }
    onCommit(nextVal, moveDir);
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      committed = true;
      onCancel();
    } else if (e.key === 'Enter') {
      e.preventDefault();
      e.stopPropagation();
      commit('down');
    } else if (e.key === 'Tab') {
      e.preventDefault();
      e.stopPropagation();
      commit(e.shiftKey ? 'prev' : 'next');
    }
  }

  function handleSelectChange() {
    commit(null);
  }

  function handleRatingClick(star: number, e: MouseEvent) {
    e.stopPropagation();
    const cur = clampRating(item[fieldKey]);
    onCommit(star === cur ? null : star, null);
  }
</script>

{#if editing}
  <div class="w-full min-w-[90px]" onclick={(e) => e.stopPropagation()} role="presentation">
    {#if field.kind === 'number' && field.format === 'rating'}
      <div class="inline-flex items-center gap-0.5 py-0.5">
        {#each Array.from({ length: MAX_RATING }, (_, i) => i + 1) as star (star)}
          <button
            type="button"
            disabled={saving}
            aria-label={t('schema.format.starLabel', { count: star })}
            class="text-sm leading-none cursor-pointer {star <= clampRating(item[fieldKey]) ? 'text-amber-500' : 'text-muted-foreground/35 hover:text-amber-400'}"
            onclick={(e) => handleRatingClick(star, e)}
          >★</button>
        {/each}
      </div>
    {:else if field.kind === 'boolean'}
      <label class="inline-flex items-center gap-1.5 text-xs cursor-pointer">
        <input
          bind:this={inputEl}
          type="checkbox"
          checked={Boolean(item[fieldKey])}
          disabled={saving}
          class="size-4 rounded border-input text-primary"
          onchange={() => commit(null)}
          onkeydown={handleKeydown}
        />
        <span>{item[fieldKey] ? t('common.yes') : t('common.no')}</span>
      </label>
    {:else if field.kind === 'select'}
      <select
        bind:this={inputEl}
        bind:value={draft}
        disabled={saving}
        class="h-7 w-full rounded border border-primary/60 bg-background px-1.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
        onchange={handleSelectChange}
        onblur={() => commit(null)}
        onkeydown={handleKeydown}
      >
        <option value="">—</option>
        {#each field.options ?? [] as opt}
          {@const val = typeof opt === 'string' ? opt : String(opt.value)}
          {@const lbl = typeof opt === 'string' ? opt : opt.label}
          <option value={val}>{lbl}</option>
        {/each}
      </select>
    {:else if field.kind === 'relation'}
      <select
        bind:this={inputEl}
        bind:value={draft}
        disabled={saving || loadingRelations}
        class="h-7 w-full rounded border border-primary/60 bg-background px-1.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
        onchange={handleSelectChange}
        onblur={() => commit(null)}
        onkeydown={handleKeydown}
      >
        <option value="">—</option>
        {#each relationOptions as opt (opt.value)}
          <option value={opt.value}>{opt.label}</option>
        {/each}
      </select>
    {:else}
      <input
        bind:this={inputEl}
        type={field.kind === 'number'
          ? 'number'
          : isDateTime
            ? 'datetime-local'
            : field.kind === 'date'
              ? 'date'
              : field.format === 'email'
                ? 'email'
                : field.format === 'phone'
                  ? 'tel'
                  : field.format === 'url'
                    ? 'url'
                    : 'text'}
        step={field.kind === 'number' ? 'any' : undefined}
        bind:value={draft}
        disabled={saving}
        class="h-7 w-full rounded border border-primary/60 bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring {field.kind === 'number' ? 'font-mono tabular-nums text-end' : ''}"
        onblur={() => commit(null)}
        onkeydown={handleKeydown}
      />
    {/if}
  </div>
{:else}
  <div class="group/cell relative flex items-center gap-1 min-w-0">
    <div class="flex-1 min-w-0 truncate">
      <ListCellValue {item} {field} {fieldKey} {slugLookup} />
    </div>
    {#if editable}
      <button
        type="button"
        class="opacity-0 group-hover/cell:opacity-75 hover:!opacity-100 size-5 shrink-0 inline-flex items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground transition-opacity cursor-pointer"
        aria-label={t('schema.inline.editCell', { field: field.label || fieldKey })}
        title={t('schema.inline.doubleClickHint')}
        onclick={(e) => {
          e.stopPropagation();
          onStartEdit();
        }}
      >
        <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 20h9"></path><path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z"></path></svg>
      </button>
    {/if}
  </div>
{/if}
