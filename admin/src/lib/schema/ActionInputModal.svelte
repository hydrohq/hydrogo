<script lang="ts">
  import Modal from '$lib/components/ui/Modal.svelte';
  import Input from '$lib/components/ui/Input.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import type { ActionInput } from '$lib/api/types';

  interface Props {
    open: boolean;
    title: string;
    inputs: ActionInput[];
    submitting?: boolean;
    error?: string | null;
    onclose: () => void;
    onsubmit: (values: Record<string, unknown>) => void;
  }

  let {
    open = $bindable(false),
    title,
    inputs,
    submitting = false,
    error = null,
    onclose,
    onsubmit,
  }: Props = $props();

  let values = $state<Record<string, any>>({});

  $effect(() => {
    if (open) {
      const next: Record<string, any> = {};
      for (const inp of inputs) {
        next[inp.id] = inp.kind === 'boolean' ? false : '';
      }
      values = next;
    }
  });

  function handleSubmit(event: Event) {
    event.preventDefault();
    const payload: Record<string, unknown> = {};
    for (const inp of inputs) {
      const raw = values[inp.id];
      if (inp.kind === 'number') {
        if (raw !== '' && raw !== null && raw !== undefined) payload[inp.id] = Number(raw);
      } else if (inp.kind === 'boolean') {
        payload[inp.id] = Boolean(raw);
      } else if (raw !== '' && raw !== null && raw !== undefined) {
        payload[inp.id] = String(raw);
      }
    }
    onsubmit(payload);
  }
</script>

<Modal bind:open {title} size="md" {onclose}>
  <form id="action-input-form" class="space-y-4" onsubmit={handleSubmit}>
    {#if error}
      <div class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive font-medium">
        {error}
      </div>
    {/if}

    {#each inputs as inp (inp.id)}
      <div class="space-y-1.5">
        {#if inp.kind === 'select'}
          <label for={`act-inp-${inp.id}`} class="text-xs font-medium text-foreground">
            {inp.label || inp.id}{#if inp.required}<span class="text-destructive"> *</span>{/if}
          </label>
          <select
            id={`act-inp-${inp.id}`}
            bind:value={values[inp.id]}
            required={inp.required}
            class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs text-foreground"
          >
            <option value="">{t('schema.selectOption')}</option>
            {#each (inp.options ?? []) as opt (opt)}
              <option value={opt}>{opt}</option>
            {/each}
          </select>
        {:else if inp.kind === 'boolean'}
          <label class="flex items-center gap-2 cursor-pointer select-none pt-1">
            <input type="checkbox" bind:checked={values[inp.id]} class="size-4 rounded border-input text-primary" />
            <span class="text-xs font-medium text-foreground">{inp.label || inp.id}</span>
          </label>
        {:else if inp.kind === 'number'}
          <Input
            id={`act-inp-${inp.id}`}
            type="number"
            label={inp.label || inp.id}
            bind:value={values[inp.id]}
            required={inp.required}
          />
        {:else if inp.kind === 'date'}
          <Input
            id={`act-inp-${inp.id}`}
            type="date"
            label={inp.label || inp.id}
            bind:value={values[inp.id]}
            required={inp.required}
          />
        {:else}
          <Input
            id={`act-inp-${inp.id}`}
            label={inp.label || inp.id}
            bind:value={values[inp.id]}
            required={inp.required}
          />
        {/if}
      </div>
    {/each}
  </form>

  {#snippet footer()}
    <div class="flex items-center justify-end gap-2">
      <button
        type="button"
        onclick={onclose}
        class="h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
      >{t('common.cancel')}</button>
      <button
        type="submit"
        form="action-input-form"
        disabled={submitting}
        class="h-8 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium disabled:opacity-50 cursor-pointer"
      >{submitting ? t('schema.action.running') : t('schema.action.run')}</button>
    </div>
  {/snippet}
</Modal>
