<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';

  export interface CommunicationItem {
    id: string;
    channel: string;
    direction?: 'inbound' | 'outbound' | string;
    status: 'queued' | 'sent' | 'failed' | 'received' | string;
    recipient_masked: string;
    subject?: string;
    snippet?: string;
    template_key?: string;
    category?: string;
    attempts: number;
    last_error?: string;
    timestamp: string;
    can_retry: boolean;
  }

  interface Props {
    endpoint: string;
    recordId?: string;
    showEmpty?: boolean;
  }

  let { endpoint, recordId, showEmpty = false }: Props = $props();

  let items = $state<CommunicationItem[]>([]);
  let loading = $state(false);
  let retryingId = $state<string | null>(null);
  let error = $state<string | null>(null);

  const commsUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/communications` : ''
  );

  function formatTime(iso: string): string {
    try {
      return new Date(iso).toLocaleString();
    } catch {
      return iso;
    }
  }

  function statusVariant(status: string): 'default' | 'secondary' | 'destructive' | 'outline' {
    if (status === 'sent') return 'secondary';
    if (status === 'failed') return 'destructive';
    return 'outline';
  }

  async function loadComms(url: string) {
    loading = true;
    error = null;
    try {
      const res = await api.get<{ data: CommunicationItem[] }>(url, { params: { limit: 20, offset: 0 } });
      const rows = Array.isArray(res?.data) ? res.data : [];
      items = rows.filter((item) => Boolean(item && item.id && item.channel && item.status));
    } catch (err) {
      if (err instanceof ApiClientError && (err.status === 404 || err.status === 501)) {
        items = [];
        return;
      }
      error = err instanceof ApiClientError ? err.message : t('schema.comms.errLoad');
    } finally {
      loading = false;
    }
  }

  async function retry(id: string) {
    if (!commsUrl) return;
    retryingId = id;
    error = null;
    try {
      await api.post(`${commsUrl}/${encodeURIComponent(id)}/retry`, {});
      await loadComms(commsUrl);
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.comms.errRetry');
    } finally {
      retryingId = null;
    }
  }

  $effect(() => {
    if (!commsUrl) {
      items = [];
      return;
    }
    void loadComms(commsUrl);
  });
</script>

{#if recordId && (showEmpty || loading || items.length > 0 || error)}
  <div class="{showEmpty ? '' : 'border-t border-border pt-3'} space-y-2.5">
    {#if !showEmpty}
      <div class="text-xs font-semibold text-foreground">{t('schema.comms.title')}</div>
    {/if}

    {#if error}
      <p class="text-xs text-destructive" role="alert">{error}</p>
    {/if}

    {#if loading}
      <div class="text-xs text-muted-foreground">{t('schema.activity.loading')}</div>
    {:else if items.length === 0 && showEmpty}
      <div class="text-xs text-muted-foreground">{t('schema.comms.empty')}</div>
    {:else if items.length > 0}
      <div class="space-y-2">
        {#each items as item (item.id)}
          <div class="rounded-lg border border-border bg-background/50 p-2.5 space-y-1 text-xs">
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-1.5 min-w-0">
                {#if item.direction === 'inbound'}
                  <Badge variant="outline" size="sm">← {t('schema.comms.inbound')}</Badge>
                {:else if item.direction === 'outbound'}
                  <Badge variant="outline" size="sm">→ {t('schema.comms.outbound')}</Badge>
                {/if}
                <Badge variant="outline" size="sm">{item.channel}</Badge>
                <Badge variant={statusVariant(item.status)} size="sm">{item.status}</Badge>
              </div>
              <span class="text-[11px] text-muted-foreground shrink-0">{formatTime(item.timestamp)}</span>
            </div>
            <div class="text-[11px] text-muted-foreground truncate">
              {item.recipient_masked}
              {#if item.subject || item.template_key}
                <span> · {item.subject || item.template_key}</span>
              {/if}
            </div>
            {#if item.snippet}
              <p class="text-[11px] text-foreground/90 whitespace-pre-wrap break-words">{item.snippet}</p>
            {/if}
            {#if item.last_error}
              <p class="text-[11px] text-destructive break-words">{item.last_error}</p>
            {/if}
            {#if item.can_retry}
              <button
                type="button"
                disabled={retryingId === item.id}
                onclick={() => retry(item.id)}
                class="h-6 px-2 rounded border border-input bg-card hover:bg-accent text-[11px] font-medium cursor-pointer disabled:opacity-50"
              >{retryingId === item.id ? t('schema.comms.retrying') : t('schema.comms.retry')}</button>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
  </div>
{/if}
