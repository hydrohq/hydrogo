<script lang="ts">
  import Modal from '$lib/components/ui/Modal.svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import type { ApiResponse, CalendarView, Collection } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import { makeIdempotencyKey } from './calendar';

  interface Props {
    open: boolean;
    collection: Collection;
    calendar: CalendarView;
    endpoint: string;
    initialDay?: string;
    initialResource?: string;
    onclose: () => void;
    oncreated: () => void;
  }

  let {
    open = $bindable(),
    collection,
    calendar,
    endpoint,
    initialDay = '',
    initialResource = '',
    onclose,
    oncreated,
  }: Props = $props();

  let title = $state('');
  let startsAt = $state('');
  let endsAt = $state('');
  let resource = $state('');
  let submitting = $state(false);
  let errorMsg = $state<string | null>(null);
  let idempotencyKey = '';

  const resourceField = $derived(
    calendar.resource_field
      ? (collection.fields ?? []).find((f) => (f.id || f.name) === calendar.resource_field)
      : undefined
  );

  $effect(() => {
    if (open) {
      const day = initialDay || new Date().toISOString().slice(0, 10);
      title = '';
      startsAt = `${day}T09:00`;
      endsAt = `${day}T10:00`;
      resource = initialResource || '';
      errorMsg = null;
      idempotencyKey = makeIdempotencyKey();
    }
  });

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    submitting = true;
    errorMsg = null;
    const payload: Record<string, unknown> = {
      [calendar.starts_at]: new Date(startsAt).toISOString(),
      [calendar.ends_at]: new Date(endsAt).toISOString(),
    };
    const titleKey = calendar.title_field || collection.title_field;
    if (titleKey && title.trim()) {
      payload[titleKey] = title.trim();
    }
    if (calendar.resource_field && resource.trim()) {
      payload[calendar.resource_field] = resource.trim();
    }
    try {
      await api.post<ApiResponse<Record<string, unknown>>>(endpoint, payload, {
        headers: { 'Idempotency-Key': idempotencyKey },
      });
      open = false;
      oncreated();
    } catch (err) {
      if (err instanceof ApiClientError) {
        const prefix = err.status === 409 ? t('schema.calendar.conflict') : err.message;
        errorMsg = err.requestId ? `${prefix} (${t('schema.requestId')}: ${err.requestId})` : prefix;
      } else {
        errorMsg = t('schema.calendar.conflict');
      }
      idempotencyKey = makeIdempotencyKey();
    } finally {
      submitting = false;
    }
  }
</script>

<Modal {open} title={t('schema.calendar.newEvent')} {onclose}>
  <form onsubmit={submit} class="flex flex-col gap-3">
    {#if calendar.title_field || collection.title_field}
      <label class="flex flex-col gap-1 text-xs font-medium text-foreground">
        <span>{t('schema.calendar.title')}</span>
        <input
          type="text"
          bind:value={title}
          class="h-9 rounded-md border border-input bg-background px-3 text-xs text-foreground"
        />
      </label>
    {/if}

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <label class="flex flex-col gap-1 text-xs font-medium text-foreground">
        <span>{t('schema.calendar.startsAt')}</span>
        <input
          type="datetime-local"
          required
          bind:value={startsAt}
          class="h-9 rounded-md border border-input bg-background px-3 text-xs text-foreground"
        />
      </label>
      <label class="flex flex-col gap-1 text-xs font-medium text-foreground">
        <span>{t('schema.calendar.endsAt')}</span>
        <input
          type="datetime-local"
          required
          bind:value={endsAt}
          class="h-9 rounded-md border border-input bg-background px-3 text-xs text-foreground"
        />
      </label>
    </div>

    {#if calendar.resource_field}
      <label class="flex flex-col gap-1 text-xs font-medium text-foreground">
        <span>{resourceField?.label || t('schema.calendar.resource')}</span>
        {#if resourceField?.kind === 'select' && resourceField.options?.length}
          <select
            bind:value={resource}
            class="h-9 rounded-md border border-input bg-background px-3 text-xs text-foreground"
          >
            <option value="">—</option>
            {#each resourceField.options as opt}
              {@const val = typeof opt === 'string' ? opt : String(opt.value)}
              {@const lbl = typeof opt === 'string' ? opt : opt.label}
              <option value={val}>{lbl}</option>
            {/each}
          </select>
        {:else}
          <input
            type="text"
            bind:value={resource}
            class="h-9 rounded-md border border-input bg-background px-3 text-xs text-foreground"
          />
        {/if}
      </label>
    {/if}

    {#if errorMsg}
      <p class="text-xs text-destructive" role="alert" data-calendar-modal-error="true">{errorMsg}</p>
    {/if}

    <div class="flex justify-end gap-2 pt-2">
      <button
        type="button"
        onclick={onclose}
        class="h-8 px-3 rounded-md border border-input bg-background text-xs font-medium hover:bg-accent cursor-pointer"
      >{t('common.cancel')}</button>
      <button
        type="submit"
        disabled={submitting}
        class="h-8 px-3 rounded-md bg-primary text-primary-foreground text-xs font-medium hover:bg-primary/90 disabled:opacity-50 cursor-pointer"
      >{t('schema.calendar.create')}</button>
    </div>
  </form>
</Modal>
