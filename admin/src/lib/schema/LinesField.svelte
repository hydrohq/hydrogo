<script lang="ts">
  import type { Field } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import { canAddLineRow, canRemoveLineRow, emptyLineRow, isComputedLineCell, type LineRow } from './lines';

  interface Props {
    field: Field;
    value?: LineRow[];
    readOnly?: boolean;
    error?: string;
  }

  let { field, value = $bindable([]), readOnly = false, error }: Props = $props();

  const rows = $derived(Array.isArray(value) ? value : []);
  const columns = $derived(field.fields ?? []);
  const fieldKey = $derived(field.id || field.name || 'lines');

  function setRows(next: LineRow[]) {
    value = next;
  }

  function addRow() {
    if (!canAddLineRow(rows.length, field, readOnly)) return;
    setRows([...rows, emptyLineRow(field)]);
  }

  function removeRow(index: number) {
    if (!canRemoveLineRow(rows.length, field, readOnly)) return;
    setRows(rows.filter((_, i) => i !== index));
  }

  function moveRow(index: number, delta: -1 | 1) {
    if (readOnly) return;
    const target = index + delta;
    if (target < 0 || target >= rows.length) return;
    const next = [...rows];
    const [item] = next.splice(index, 1);
    next.splice(target, 0, item);
    setRows(next);
  }

  function updateCell(index: number, colId: string, nextValue: unknown) {
    const next = rows.map((r, i) => (i === index ? { ...r, [colId]: nextValue } : r));
    setRows(next);
  }

  function optionValue(opt: string | { label: string; value: string | number }): string {
    return typeof opt === 'string' ? opt : String(opt.value);
  }

  function optionLabel(opt: string | { label: string; value: string | number }): string {
    return typeof opt === 'string' ? opt : opt.label;
  }
</script>

<div class="flex flex-col gap-2" data-lines-field={fieldKey}>
  <div class="flex items-center justify-between gap-2">
    <span class="text-xs font-medium text-foreground">
      {field.label || fieldKey}{#if field.required}<span class="text-destructive"> *</span>{/if}
    </span>
    <div class="flex items-center gap-2">
      <span class="text-[11px] text-muted-foreground">
        {t('schema.lines.rowCount', { count: rows.length })}
      </span>
      {#if !readOnly}
        <button
          type="button"
          class="h-7 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground disabled:opacity-40 cursor-pointer"
          disabled={!canAddLineRow(rows.length, field, readOnly)}
          onclick={addRow}
        >
          + {t('schema.lines.addRow')}
        </button>
      {/if}
    </div>
  </div>

  {#if rows.length === 0}
    <div class="rounded-lg border border-dashed border-border bg-muted/20 px-4 py-5 text-center text-xs text-muted-foreground">
      {t('schema.lines.empty')}
    </div>
  {:else}
    <div class="overflow-x-auto rounded-lg border border-border bg-background">
      <table class="w-full min-w-[640px] text-xs">
        <thead class="bg-muted/40 border-b border-border text-muted-foreground">
          <tr>
            <th class="px-2.5 py-2 text-left font-medium w-8">#</th>
            {#each columns as col (col.id || col.name)}
              <th class="px-2.5 py-2 text-left font-medium whitespace-nowrap">
                {col.label || col.id || col.name}{#if col.required}<span class="text-destructive"> *</span>{/if}
              </th>
            {/each}
            {#if !readOnly}
              <th class="px-2 py-2 text-right font-medium w-24"></th>
            {/if}
          </tr>
        </thead>
        <tbody class="divide-y divide-border">
          {#each rows as row, rowIndex (rowIndex)}
            <tr>
              <td class="px-2.5 py-2 text-muted-foreground font-mono">{rowIndex + 1}</td>
              {#each columns as col (col.id || col.name)}
                {@const colId = col.id || col.name || ''}
                {@const computedCell = isComputedLineCell(field, colId)}
                {@const cellReadOnly = readOnly || Boolean(col.read_only) || computedCell}
                <td class="px-2 py-1.5 align-middle min-w-[110px]">
                  {#if cellReadOnly}
                    <span
                      class="block px-2 py-1 rounded bg-muted/40 font-mono text-muted-foreground"
                      data-lines-readonly-cell={colId}
                    >
                      {row[colId] === undefined || row[colId] === null || row[colId] === ''
                        ? computedCell
                          ? t('schema.lines.computed')
                          : '—'
                        : String(row[colId])}
                    </span>
                  {:else if col.kind === 'boolean'}
                    <input
                      type="checkbox"
                      aria-label={col.label || colId}
                      checked={Boolean(row[colId])}
                      onchange={(e) => updateCell(rowIndex, colId, (e.currentTarget as HTMLInputElement).checked)}
                      class="h-4 w-4 rounded border-input accent-primary"
                    />
                  {:else if col.kind === 'select'}
                    <select
                      aria-label={col.label || colId}
                      value={String(row[colId] ?? '')}
                      onchange={(e) => updateCell(rowIndex, colId, (e.currentTarget as HTMLSelectElement).value)}
                      class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground"
                    >
                      <option value="">—</option>
                      {#each col.options ?? [] as opt}
                        <option value={optionValue(opt)}>{optionLabel(opt)}</option>
                      {/each}
                    </select>
                  {:else if col.widget === 'textarea' || col.kind === 'textarea' || col.kind === 'richtext'}
                    <textarea
                      rows="1"
                      aria-label={col.label || colId}
                      value={String(row[colId] ?? '')}
                      oninput={(e) => updateCell(rowIndex, colId, (e.currentTarget as HTMLTextAreaElement).value)}
                      class="w-full rounded-md border border-input bg-background px-2 py-1 text-xs text-foreground"
                    ></textarea>
                  {:else if col.kind === 'number'}
                    <input
                      type="number"
                      step="any"
                      aria-label={col.label || colId}
                      value={row[colId] === undefined || row[colId] === null ? '' : String(row[colId])}
                      oninput={(e) => updateCell(rowIndex, colId, (e.currentTarget as HTMLInputElement).value)}
                      class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs font-mono text-foreground"
                    />
                  {:else if col.kind === 'date'}
                    <input
                      type={col.widget === 'datetime-local' ? 'datetime-local' : 'date'}
                      aria-label={col.label || colId}
                      value={String(row[colId] ?? '')}
                      oninput={(e) => updateCell(rowIndex, colId, (e.currentTarget as HTMLInputElement).value)}
                      class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground"
                    />
                  {:else}
                    <input
                      type="text"
                      aria-label={col.label || colId}
                      value={String(row[colId] ?? '')}
                      oninput={(e) => updateCell(rowIndex, colId, (e.currentTarget as HTMLInputElement).value)}
                      class="h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground"
                    />
                  {/if}
                </td>
              {/each}
              {#if !readOnly}
                <td class="px-2 py-1.5 text-right whitespace-nowrap">
                  <div class="inline-flex items-center gap-1">
                    <button
                      type="button"
                      aria-label={t('schema.lines.moveUp')}
                      disabled={rowIndex === 0}
                      onclick={() => moveRow(rowIndex, -1)}
                      class="h-7 w-7 rounded border border-input hover:bg-accent disabled:opacity-30 cursor-pointer"
                    >↑</button>
                    <button
                      type="button"
                      aria-label={t('schema.lines.moveDown')}
                      disabled={rowIndex === rows.length - 1}
                      onclick={() => moveRow(rowIndex, 1)}
                      class="h-7 w-7 rounded border border-input hover:bg-accent disabled:opacity-30 cursor-pointer"
                    >↓</button>
                    <button
                      type="button"
                      aria-label={t('schema.lines.removeRow')}
                      disabled={!canRemoveLineRow(rows.length, field, readOnly)}
                      onclick={() => removeRow(rowIndex)}
                      class="h-7 w-7 rounded border border-input hover:bg-destructive/10 hover:text-destructive disabled:opacity-30 cursor-pointer"
                    >×</button>
                  </div>
                </td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  {#if error}
    <p class="text-xs text-destructive">{error}</p>
  {/if}
</div>
