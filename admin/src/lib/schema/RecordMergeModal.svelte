<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import type { Field } from '$lib/api/types';
  import Modal from '$lib/components/ui/Modal.svelte';

  interface Props {
    open: boolean;
    endpoint: string;
    records: Record<string, any>[];
    fields: Field[];
    onclose: () => void;
    ondone: () => void;
  }

  let { open, endpoint, records, fields, onclose, ondone }: Props = $props();

  const recA = $derived(records[0]);
  const recB = $derived(records[1]);

  let primaryId = $state('');
  let choices = $state<Record<string, 'a' | 'b'>>({});
  let saving = $state(false);
  let error = $state('');

  const fieldIdOf = (f: Field): string => f.id ?? f.name ?? '';
  const fieldText = (f: Field): string => f.label || fieldIdOf(f);

  const diffFields = $derived.by(() => {
    if (!recA || !recB) return [];
    return fields.filter((f) => {
      const k = fieldIdOf(f);
      if (!k || f.read_only || ['lines', 'attachment', 'media'].includes(f.kind)) return false;
      return JSON.stringify(recA[k] ?? null) !== JSON.stringify(recB[k] ?? null);
    });
  });

  $effect(() => {
    if (open && recA && recB) {
      primaryId = String(recA.id);
      const next: Record<string, 'a' | 'b'> = {};
      for (const f of diffFields) next[fieldIdOf(f)] = 'a';
      choices = next;
      error = '';
    }
  });

  function formatVal(val: unknown): string {
    if (val === null || val === undefined || val === '') return '—';
    if (typeof val === 'object') return JSON.stringify(val);
    return String(val);
  }

  async function submit() {
    if (!recA || !recB || !primaryId) return;
    const isPrimaryA = primaryId === String(recA.id);
    const primary = isPrimaryA ? recA : recB;
    const secondary = isPrimaryA ? recB : recA;
    const overrides: Record<string, unknown> = {};
    for (const f of diffFields) {
      const k = fieldIdOf(f);
      const pick = choices[k] ?? (isPrimaryA ? 'a' : 'b');
      const pickedRec = pick === 'a' ? recA : recB;
      if (pickedRec.id !== primary.id) {
        overrides[k] = pickedRec[k] ?? null;
      }
    }
    saving = true;
    error = '';
    try {
      await api.post(`${endpoint.replace(/\/+$/, '')}/_merge`, {
        primary_id: String(primary.id),
        secondary_ids: [String(secondary.id)],
        primary_version: Number(primary.version) || 0,
        fields: overrides,
      });
      ondone();
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.merge.failed');
    } finally {
      saving = false;
    }
  }
</script>

<Modal {open} title={t('schema.merge.title')} {onclose}>
  {#if recA && recB}
    <div class="space-y-4">
      <p class="text-xs text-muted-foreground">{t('schema.merge.desc')}</p>

      <div class="grid grid-cols-2 gap-2 text-xs">
        <button
          type="button"
          onclick={() => { primaryId = String(recA.id); }}
          class="rounded-md border p-2 text-left cursor-pointer {primaryId === String(recA.id) ? 'border-primary bg-primary/10 font-medium' : 'border-border bg-background'}"
        >
          <div class="text-[10px] text-muted-foreground">{primaryId === String(recA.id) ? t('schema.merge.keep') : t('schema.merge.remove')}</div>
          <div class="truncate">{recA.id}</div>
        </button>
        <button
          type="button"
          onclick={() => { primaryId = String(recB.id); }}
          class="rounded-md border p-2 text-left cursor-pointer {primaryId === String(recB.id) ? 'border-primary bg-primary/10 font-medium' : 'border-border bg-background'}"
        >
          <div class="text-[10px] text-muted-foreground">{primaryId === String(recB.id) ? t('schema.merge.keep') : t('schema.merge.remove')}</div>
          <div class="truncate">{recB.id}</div>
        </button>
      </div>

      {#if diffFields.length > 0}
        <div class="max-h-60 overflow-y-auto space-y-2 border-t border-border pt-3">
          {#each diffFields as f (fieldIdOf(f))}
            {@const k = fieldIdOf(f)}
            <div class="space-y-1 text-xs">
              <div class="font-medium text-foreground">{fieldText(f)}</div>
              <div class="grid grid-cols-2 gap-2">
                <label class="flex items-center gap-1.5 rounded border px-2 py-1.5 cursor-pointer {choices[k] === 'a' ? 'border-primary bg-primary/5' : 'border-border'}">
                  <input type="radio" name={`merge-${k}`} checked={choices[k] === 'a'} onchange={() => { choices = { ...choices, [k]: 'a' }; }} />
                  <span class="truncate">{formatVal(recA[k])}</span>
                </label>
                <label class="flex items-center gap-1.5 rounded border px-2 py-1.5 cursor-pointer {choices[k] === 'b' ? 'border-primary bg-primary/5' : 'border-border'}">
                  <input type="radio" name={`merge-${k}`} checked={choices[k] === 'b'} onchange={() => { choices = { ...choices, [k]: 'b' }; }} />
                  <span class="truncate">{formatVal(recB[k])}</span>
                </label>
              </div>
            </div>
          {/each}
        </div>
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
          disabled={saving}
          onclick={submit}
          class="h-8 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium disabled:opacity-50 cursor-pointer"
        >{saving ? t('schema.merge.merging') : t('schema.merge.confirm')}</button>
      </div>
    </div>
  {/if}
</Modal>
