<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import { actionButtonClasses, resolveConfirmPrompt } from './confirm';
  import { t } from '$lib/i18n/index.svelte';
  import type { ApiResponse, CollectionAction, CollectionConversion } from '$lib/api/types';
  import ActionInputModal from './ActionInputModal.svelte';

  export interface ResolvedAction {
    label: string;
    href: string;
    isSvg: boolean;
  }

  interface Props {
    actions: ResolvedAction[];
    declarativeActions?: CollectionAction[];
    conversions?: CollectionConversion[];
    canAmend?: boolean;
    endpoint?: string;
    recordId?: string;
    version?: number;
    onactiondone?: (message: string) => void;
    onamended?: (newId: string) => void;
    onconverted?: (targetType: string, targetId: string) => void;
  }

  let {
    actions,
    declarativeActions = [],
    conversions = [],
    canAmend = false,
    endpoint = '',
    recordId,
    version = 0,
    onactiondone,
    onamended,
    onconverted,
  }: Props = $props();

  let runningId = $state<string | null>(null);
  let convertingId = $state<string | null>(null);
  let amending = $state(false);
  let modalAction = $state<CollectionAction | null>(null);
  let modalError = $state<string | null>(null);
  let cardError = $state<string | null>(null);

  const visible = $derived(
    actions.length > 0 || (Boolean(recordId) && (declarativeActions.length > 0 || conversions.length > 0 || canAmend))
  );

  function newIdempotencyKey(): string {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
      return crypto.randomUUID();
    }
    return `act-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  }

  async function executeAction(act: CollectionAction, inputs: Record<string, unknown>) {
    if (!endpoint || !recordId || !act.id) return;
    runningId = act.id;
    modalError = null;
    cardError = null;
    try {
      await api.post(
        `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/actions/${encodeURIComponent(act.id)}`,
        { version: Number(version) || 0, inputs },
        { headers: { 'Idempotency-Key': newIdempotencyKey() } }
      );
      modalAction = null;
      onactiondone?.(t('schema.action.done', { label: act.label }));
    } catch (err) {
      const msg = err instanceof ApiClientError ? err.message : t('schema.action.failed');
      if (modalAction) modalError = msg;
      else cardError = msg;
    } finally {
      runningId = null;
    }
  }

  async function triggerAction(act: CollectionAction) {
    cardError = null;
    modalError = null;
    if (act.inputs && act.inputs.length > 0) {
      modalAction = act;
      return;
    }
    const prompt = resolveConfirmPrompt(act.confirm, {
      defaultEnabled: false,
      title: act.label,
      confirmLabel: act.label,
      style: act.style,
    });
    if (prompt) {
      const ok = await confirmAction({ ...prompt, cancelLabel: t('common.cancel') });
      if (!ok) return;
    }
    void executeAction(act, {});
  }

  async function submitModalAction(vals: Record<string, unknown>) {
    if (!modalAction) return;
    const act = modalAction;
    const prompt = resolveConfirmPrompt(act.confirm, {
      defaultEnabled: false,
      title: act.label,
      confirmLabel: act.label,
      style: act.style,
    });
    if (prompt) {
      const ok = await confirmAction({ ...prompt, cancelLabel: t('common.cancel') });
      if (!ok) return;
    }
    await executeAction(act, vals);
  }

  async function handleConvert(conv: CollectionConversion) {
    if (!endpoint || !recordId || !conv.id) return;
    const prompt = resolveConfirmPrompt(conv.confirm, {
      defaultEnabled: true,
      title: t('schema.convert.title', { label: conv.label }),
      description: t('schema.convert.desc', { target: conv.target }),
      confirmLabel: t('schema.convert.confirm'),
      style: conv.style,
    });
    if (prompt) {
      const ok = await confirmAction({ ...prompt, cancelLabel: t('common.cancel') });
      if (!ok) return;
    }
    convertingId = conv.id;
    cardError = null;
    try {
      const res = await api.post<ApiResponse<Record<string, any>> & { meta?: { target_type?: string } }>(
        `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/convert/${encodeURIComponent(conv.id)}`,
        { version: Number(version) || 0 },
        { headers: { 'Idempotency-Key': newIdempotencyKey() } }
      );
      const nextId = res?.data?.id ? String(res.data.id) : '';
      const targetType = res?.meta?.target_type || conv.target;
      if (nextId) onconverted?.(targetType, nextId);
    } catch (err) {
      cardError = err instanceof ApiClientError ? err.message : t('schema.convert.failed');
    } finally {
      convertingId = null;
    }
  }

  async function handleAmend() {
    if (!endpoint || !recordId) return;
    const ok = await confirmAction({
      title: t('schema.amend.title'),
      description: t('schema.amend.desc'),
      confirmLabel: t('schema.amend.confirm'),
      cancelLabel: t('common.cancel'),
      variant: 'primary',
    });
    if (!ok) return;
    amending = true;
    cardError = null;
    try {
      const res = await api.post<ApiResponse<Record<string, any>>>(
        `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/amend`,
        { version: Number(version) || 0 }
      );
      const nextId = res?.data?.id ? String(res.data.id) : '';
      if (nextId) onamended?.(nextId);
    } catch (err) {
      cardError = err instanceof ApiClientError ? err.message : t('schema.amend.failed');
    } finally {
      amending = false;
    }
  }
</script>

{#if visible}
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-3">
    <div class="text-xs font-semibold text-foreground">{t('schema.actions')}</div>

    {#if cardError}
      <div class="rounded-md border border-destructive/40 bg-destructive/10 px-2.5 py-1.5 text-xs text-destructive">
        {cardError}
      </div>
    {/if}

    {#if recordId && conversions.length > 0}
      {#each conversions as conv (conv.id)}
        <button
          type="button"
          disabled={convertingId === conv.id}
          onclick={() => handleConvert(conv)}
          class="w-full inline-flex items-center justify-between {actionButtonClasses(conv.style || 'primary')}"
        >
          <span>{convertingId === conv.id ? t('schema.convert.running') : conv.label}</span>
          <span aria-hidden="true">→</span>
        </button>
      {/each}
    {/if}

    {#if recordId && canAmend}
      <button
        type="button"
        disabled={amending}
        onclick={handleAmend}
        class="w-full h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground disabled:opacity-50 cursor-pointer transition-colors"
      >{amending ? t('schema.action.running') : t('schema.amend.button')}</button>
    {/if}

    {#if recordId && declarativeActions.length > 0}
      {#each declarativeActions as act (act.id)}
        <button
          type="button"
          disabled={runningId === act.id}
          onclick={() => triggerAction(act)}
          class="w-full {actionButtonClasses(act.style)}"
        >{runningId === act.id ? t('schema.action.running') : act.label}</button>
      {/each}
    {/if}

    {#each actions as act (act.href)}
      {#if act.isSvg}
        <div class="rounded-lg border border-border bg-background p-3 flex items-center justify-between gap-3">
          <img
            src={act.href}
            alt={act.label}
            class="size-16 rounded bg-white p-1 border border-border"
            onerror={(e) => { (e.currentTarget as HTMLElement).style.display = 'none'; }}
          />
          <a
            href={act.href}
            download
            class="inline-flex items-center h-8 px-3 rounded-md border border-input bg-card hover:bg-accent text-xs font-medium text-foreground"
          >{t('schema.downloadSvg')}</a>
        </div>
      {:else}
        <a
          href={act.href}
          target="_blank"
          rel="noopener noreferrer"
          class="w-full inline-flex items-center justify-between h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors"
        >
          <span>{act.label}</span>
          <span>↗</span>
        </a>
      {/if}
    {/each}
  </div>
{/if}

{#if modalAction}
  <ActionInputModal
    open={true}
    title={modalAction.label}
    inputs={modalAction.inputs ?? []}
    submitting={runningId === modalAction.id}
    error={modalError}
    onclose={() => { modalAction = null; modalError = null; }}
    onsubmit={(vals) => void submitModalAction(vals)}
  />
{/if}
