<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';

  export interface AttachmentItem {
    id: string;
    field_id: string;
    filename: string;
    mime_type: string;
    size_bytes: number;
    visibility: string;
    created_by?: string;
    created_at: string;
  }

  interface Props {
    endpoint: string;
    recordId?: string;
    fieldId: string;
    label: string;
    required?: boolean;
    readOnly?: boolean;
    error?: string;
  }

  let { endpoint, recordId, fieldId, label, required = false, readOnly = false, error }: Props = $props();

  let items = $state<AttachmentItem[]>([]);
  let loading = $state(false);
  let uploading = $state(false);
  let deletingId = $state<string | null>(null);
  let localError = $state<string | null>(null);
  let fileInputEl = $state<HTMLInputElement | null>(null);

  const baseUrl = $derived(
    recordId ? `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/attachments` : ''
  );

  function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes < 1024) return `${Math.max(0, bytes || 0)} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  async function loadAttachments(url: string, field: string) {
    loading = true;
    localError = null;
    try {
      const res = await api.get<{ data: AttachmentItem[] }>(url, {
        params: { field_id: field },
      });
      items = Array.isArray(res?.data) ? res.data : [];
    } catch (err) {
      localError = err instanceof ApiClientError ? err.message : t('schema.attachment.errLoad');
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    if (!baseUrl) {
      items = [];
      return;
    }
    void loadAttachments(baseUrl, fieldId);
  });

  async function handleFileSelect(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file || !baseUrl) return;
    uploading = true;
    localError = null;
    try {
      const formData = new FormData();
      formData.append('field_id', fieldId);
      formData.append('file', file);
      const res = await api.upload<{ data: AttachmentItem }>(baseUrl, formData);
      if (res?.data) {
        items = [...items, res.data];
      }
    } catch (err) {
      localError = err instanceof ApiClientError ? err.message : t('schema.attachment.errUpload');
    } finally {
      uploading = false;
      input.value = '';
    }
  }

  async function handleDelete(attId: string, filename = attId) {
    if (!baseUrl || readOnly) return;
    const ok = await confirmAction({
      title: t('schema.attachment.confirmDeleteTitle'),
      description: t('schema.attachment.confirmDeleteDesc', { name: filename }),
      confirmLabel: t('common.delete'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    deletingId = attId;
    localError = null;
    try {
      await api.delete(`${baseUrl}/${encodeURIComponent(attId)}`);
      items = items.filter((item) => item.id !== attId);
    } catch (err) {
      localError = err instanceof ApiClientError ? err.message : t('schema.attachment.errDelete');
    } finally {
      deletingId = null;
    }
  }
</script>

<div class="space-y-2">
  <div class="flex items-center justify-between gap-2">
    <span class="text-xs font-medium text-foreground">
      {label}{#if required}<span class="text-destructive"> *</span>{/if}
    </span>
    <Badge variant="outline" class="text-[10px]">{t('schema.attachment.privateBadge')}</Badge>
  </div>

  {#if !recordId}
    <div class="rounded-md border border-dashed border-border bg-muted/30 px-3 py-2.5 text-xs text-muted-foreground">
      {t('schema.attachment.saveFirst')}
    </div>
  {:else}
    <div class="rounded-md border border-border bg-background divide-y divide-border">
      {#if loading}
        <div class="px-3 py-2.5 text-xs text-muted-foreground">{t('schema.attachment.loading')}</div>
      {:else if items.length === 0}
        <div class="px-3 py-2.5 text-xs text-muted-foreground">{t('schema.attachment.empty')}</div>
      {:else}
        {#each items as att (att.id)}
          <div class="flex items-center justify-between gap-3 px-3 py-2 text-xs">
            <div class="min-w-0 flex-1">
              <div class="truncate font-medium text-foreground">{att.filename}</div>
              <div class="text-[11px] text-muted-foreground">{formatBytes(att.size_bytes)}</div>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <a
                href={`${baseUrl}/${encodeURIComponent(att.id)}`}
                download={att.filename}
                class="rounded border border-input bg-background px-2.5 py-1 text-[11px] font-medium text-foreground hover:bg-accent transition-colors"
              >{t('schema.attachment.download')}</a>
              {#if !readOnly}
                <button
                  type="button"
                  disabled={deletingId === att.id}
                  onclick={() => handleDelete(att.id, att.filename)}
                  class="rounded border border-input bg-background px-2.5 py-1 text-[11px] font-medium text-destructive hover:bg-destructive/10 disabled:opacity-50 cursor-pointer transition-colors"
                >{t('schema.attachment.delete')}</button>
              {/if}
            </div>
          </div>
        {/each}
      {/if}
    </div>

    {#if !readOnly}
      <div class="flex items-center gap-2">
        <input
          bind:this={fileInputEl}
          type="file"
          class="hidden"
          aria-label={label}
          disabled={uploading}
          onchange={handleFileSelect}
        />
        <button
          type="button"
          disabled={uploading}
          onclick={() => fileInputEl?.click()}
          class="h-8 rounded-md border border-input bg-background px-3 text-xs font-medium text-foreground hover:bg-accent disabled:opacity-50 cursor-pointer transition-colors"
        >{uploading ? t('schema.attachment.uploading') : t('schema.attachment.upload')}</button>
      </div>
    {/if}
  {/if}

  {#if localError || error}
    <p class="text-xs text-destructive font-medium">{localError || error}</p>
  {/if}
</div>
