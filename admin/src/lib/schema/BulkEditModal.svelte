<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import type { Field } from '$lib/api/types';
  import Modal from '$lib/components/ui/Modal.svelte';

  interface Props {
    open: boolean;
    endpoint: string;
    ids: string[];
    versions?: Record<string, number>;
    fields: Field[];
    onclose: () => void;
    ondone: () => void;
  }

  let { open, endpoint, ids, versions = {}, fields, onclose, ondone }: Props = $props();

  const fieldIdOf = (f: Field): string => f.id ?? f.name ?? '';
  const fieldText = (f: Field): string => f.label || fieldIdOf(f);

  const editableFields = $derived(
    fields.filter(
      (f) =>
        Boolean(fieldIdOf(f)) &&
        !f.read_only &&
        !['lines', 'attachment', 'media', 'richtext', 'json', 'relation'].includes(f.kind)
    )
  );

  let selectedFieldId = $state('');
  let textVal = $state('');
  let boolVal = $state(false);
  let saving = $state(false);
  let error = $state('');

  const activeField = $derived(editableFields.find((f) => fieldIdOf(f) === selectedFieldId) ?? editableFields[0]);

  $effect(() => {
    if (open && !selectedFieldId && editableFields.length > 0) {
      selectedFieldId = fieldIdOf(editableFields[0]);
    }
  });

  function optionValue(opt: unknown): string {
    return typeof opt === 'string' ? opt : String((opt as { value?: string })?.value ?? '');
  }

  function optionLabel(opt: unknown): string {
    return typeof opt === 'string' ? opt : String((opt as { label?: string; value?: string })?.label ?? (opt as { value?: string })?.value ?? '');
  }

  async function submit() {
    if (!activeField || ids.length === 0) return;
    saving = true;
    error = '';
    let value: unknown = textVal;
    if (activeField.kind === 'boolean') {
      value = boolVal;
    } else if (activeField.kind === 'number') {
      const parsed = Number(textVal);
      if (textVal.trim() === '' || Number.isNaN(parsed)) {
        error = t('schema.bulkEdit.invalidNumber');
        saving = false;
        return;
      }
      value = parsed;
    }
    const targetKey = fieldIdOf(activeField);
    try {
      await api.post(`${endpoint.replace(/\/+$/, '')}/_bulk-update`, {
        ids,
        fields: { [targetKey]: value },
        versions,
      });
      textVal = '';
      boolVal = false;
      ondone();
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.bulkEdit.failed');
    } finally {
      saving = false;
    }
  }
</script>

<Modal {open} title={t('schema.bulkEdit.title', { count: ids.length })} {onclose}>
  <div class="space-y-4">
    {#if editableFields.length === 0}
      <p class="text-xs text-muted-foreground">{t('schema.bulkEdit.noFields')}</p>
    {:else}
      <div class="space-y-1.5">
        <label for="bulk-edit-field" class="text-xs font-medium text-foreground">{t('schema.bulkEdit.field')}</label>
        <select
          id="bulk-edit-field"
          bind:value={selectedFieldId}
          onchange={() => { textVal = ''; boolVal = false; error = ''; }}
          class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-sm text-foreground"
        >
          {#each editableFields as f (fieldIdOf(f))}
            <option value={fieldIdOf(f)}>{fieldText(f)}</option>
          {/each}
        </select>
      </div>

      {#if activeField}
        <div class="space-y-1.5">
          <label for="bulk-edit-value" class="text-xs font-medium text-foreground">{t('schema.bulkEdit.value')}</label>
          {#if activeField.kind === 'boolean'}
            <label class="inline-flex items-center gap-2 text-sm text-foreground cursor-pointer">
              <input id="bulk-edit-value" type="checkbox" bind:checked={boolVal} class="rounded border-input" />
              <span>{boolVal ? t('common.yes') : t('common.no')}</span>
            </label>
          {:else if activeField.kind === 'select' && activeField.options?.length}
            <select
              id="bulk-edit-value"
              bind:value={textVal}
              class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-sm text-foreground"
            >
              <option value="">{t('schema.bulkEdit.selectOption')}</option>
              {#each activeField.options as opt (optionValue(opt))}
                <option value={optionValue(opt)}>{optionLabel(opt)}</option>
              {/each}
            </select>
          {:else if activeField.kind === 'number'}
            <input
              id="bulk-edit-value"
              type="number"
              step="any"
              bind:value={textVal}
              class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-sm text-foreground"
            />
          {:else if activeField.kind === 'date'}
            <input
              id="bulk-edit-value"
              type="date"
              bind:value={textVal}
              class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-sm text-foreground"
            />
          {:else}
            <input
              id="bulk-edit-value"
              type="text"
              bind:value={textVal}
              class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-sm text-foreground"
            />
          {/if}
        </div>
      {/if}
    {/if}

    {#if error}
      <p class="text-xs text-destructive" role="alert">{error}</p>
    {/if}

    <div class="flex justify-end gap-2 pt-2">
      <button
        type="button"
        onclick={onclose}
        class="h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
      >{t('common.cancel')}</button>
      <button
        type="button"
        disabled={saving || !activeField}
        onclick={submit}
        class="h-8 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium disabled:opacity-50 cursor-pointer"
      >{saving ? t('schema.bulkEdit.saving') : t('schema.bulkEdit.apply')}</button>
    </div>
  </div>
</Modal>
