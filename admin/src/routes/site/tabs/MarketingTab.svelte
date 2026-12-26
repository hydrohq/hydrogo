<script lang="ts">
  import { onMount } from 'svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import type { ApiResponse } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import Input from '$lib/components/ui/Input.svelte';

  interface MetaMarketingState {
    available: boolean;
    enabled: boolean;
    pixel_id?: string;
    has_access_token?: boolean;
    access_token_hint?: string;
    test_event_code?: string;
    locked_by_config?: boolean;
    catalog_feed_url?: string;
    google_feed_url?: string;
    outbox_pending?: number;
  }

  let loading = $state(true);
  let saving = $state(false);
  let testing = $state(false);
  let copiedKey = $state<string | null>(null);
  let status = $state<MetaMarketingState>({
    available: false,
    enabled: false,
  });
  let enabled = $state(false);
  let pixelId = $state('');
  let accessToken = $state('');
  let testEventCode = $state('');
  let errorMsg = $state<string | null>(null);
  let successMsg = $state<string | null>(null);
  let testResult = $state<{ events_received?: number; fbtrace_id?: string } | null>(null);

  function applyState(next: MetaMarketingState) {
    status = next;
    enabled = !!next.enabled;
    pixelId = next.pixel_id ?? '';
    testEventCode = next.test_event_code ?? '';
  }

  async function load() {
    loading = true;
    errorMsg = null;
    try {
      const res = await api.get<ApiResponse<MetaMarketingState>>('/api/v1/admin/commerce/marketing/meta');
      if (res?.data) applyState(res.data);
    } catch (err: unknown) {
      errorMsg = err instanceof ApiClientError ? err.message : t('site.marketing.loadFailed');
    } finally {
      loading = false;
    }
  }

  async function handleSave(e: SubmitEvent) {
    e.preventDefault();
    if (!status.available || status.locked_by_config) return;
    if (status.enabled && !enabled) {
      const ok = await confirmAction({
        title: t('site.marketing.confirmDisableTitle'),
        description: t('site.marketing.confirmDisableDesc'),
        confirmLabel: t('site.marketing.disable'),
        cancelLabel: t('common.cancel'),
        variant: 'destructive',
      });
      if (!ok) return;
    }
    saving = true;
    errorMsg = null;
    successMsg = null;
    testResult = null;
    try {
      const res = await api.put<ApiResponse<MetaMarketingState>>('/api/v1/admin/commerce/marketing/meta', {
        enabled,
        pixel_id: pixelId.trim(),
        access_token: accessToken.trim(),
        test_event_code: testEventCode.trim(),
      });
      if (res?.data) applyState(res.data);
      accessToken = '';
      successMsg = t('site.marketing.saved');
    } catch (err: unknown) {
      errorMsg = err instanceof ApiClientError ? err.message : t('site.marketing.saveFailed');
    } finally {
      saving = false;
    }
  }

  async function handleTestEvent() {
    if (!status.available) return;
    testing = true;
    errorMsg = null;
    successMsg = null;
    testResult = null;
    try {
      const res = await api.post<ApiResponse<{ events_received?: number; fbtrace_id?: string }>>(
        '/api/v1/admin/commerce/marketing/meta/test',
        { test_event_code: testEventCode.trim() },
      );
      testResult = res?.data ?? {};
      successMsg = t('site.marketing.testSent');
    } catch (err: unknown) {
      errorMsg = err instanceof ApiClientError ? err.message : t('site.marketing.testFailed');
    } finally {
      testing = false;
    }
  }

  async function copyUrl(key: string, value: string | undefined) {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      copiedKey = key;
      setTimeout(() => {
        if (copiedKey === key) copiedKey = null;
      }, 1800);
    } catch {
      copiedKey = null;
    }
  }

  onMount(() => {
    void load();
  });
</script>

<div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-6">
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div>
      <h3 class="text-sm font-semibold text-foreground">{t('site.marketing.title')}</h3>
      <p class="text-xs text-muted-foreground mt-0.5">{t('site.marketing.help')}</p>
    </div>
    {#if !loading && status.available}
      <Badge variant={status.enabled ? 'success' : 'secondary'} class="text-[10px]">
        {status.enabled ? t('site.marketing.enabled') : t('site.marketing.disabled')}
      </Badge>
    {/if}
  </div>

  {#if errorMsg}
    <div class="p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs" role="alert">
      {errorMsg}
    </div>
  {/if}
  {#if successMsg}
    <div class="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-700 dark:text-emerald-300 text-xs" role="status">
      <span>{successMsg}</span>
      {#if testResult?.fbtrace_id}
        <span class="font-mono ml-2">fbtrace_id: {testResult.fbtrace_id}</span>
      {/if}
      {#if typeof testResult?.events_received === 'number'}
        <span class="font-mono ml-2">({testResult.events_received})</span>
      {/if}
    </div>
  {/if}

  {#if loading}
    <div class="py-8 text-center text-xs text-muted-foreground">{t('site.marketing.loading')}</div>
  {:else}
    <div class="space-y-3 rounded-lg border border-border bg-muted/20 p-4">
      <div>
        <h4 class="text-xs font-semibold text-foreground">{t('site.marketing.feedsTitle')}</h4>
        <p class="text-[11px] text-muted-foreground mt-0.5">{t('site.marketing.feedsHelp')}</p>
      </div>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3 text-[11px]">
        <div>
          <div class="font-medium text-muted-foreground mb-1">{t('site.marketing.metaFeedLabel')}</div>
          <div class="flex items-center gap-2">
            <div class="flex-1 font-mono text-foreground bg-background rounded border border-border px-2.5 py-1.5 truncate">
              {status.catalog_feed_url || '/feeds/meta-catalog.xml'}
            </div>
            <Button variant="outline" size="sm" onclick={() => copyUrl('meta', status.catalog_feed_url || '/feeds/meta-catalog.xml')}>
              {copiedKey === 'meta' ? t('site.marketing.copied') : t('site.marketing.copy')}
            </Button>
          </div>
        </div>
        <div>
          <div class="font-medium text-muted-foreground mb-1">{t('site.marketing.googleFeedLabel')}</div>
          <div class="flex items-center gap-2">
            <div class="flex-1 font-mono text-foreground bg-background rounded border border-border px-2.5 py-1.5 truncate">
              {status.google_feed_url || '/google-shopping.xml'}
            </div>
            <Button variant="outline" size="sm" onclick={() => copyUrl('google', status.google_feed_url || '/google-shopping.xml')}>
              {copiedKey === 'google' ? t('site.marketing.copied') : t('site.marketing.copy')}
            </Button>
          </div>
        </div>
      </div>
    </div>

    {#if !status.available}
      <div class="rounded-lg border border-border bg-muted/20 p-4 text-xs text-muted-foreground">
        {t('site.marketing.unavailable')}
      </div>
    {:else}
      <form onsubmit={handleSave} class="space-y-4">
        <div class="flex items-center justify-between gap-4 rounded-lg border border-border bg-muted/20 p-4">
          <div>
            <span class="text-xs font-semibold text-foreground block">{t('site.marketing.capiToggleTitle')}</span>
            <span class="text-[11px] text-muted-foreground block mt-0.5">{t('site.marketing.capiToggleHelp')}</span>
          </div>
          <label class="relative inline-flex items-center cursor-pointer">
            <input type="checkbox" bind:checked={enabled} disabled={status.locked_by_config} class="sr-only peer" />
            <div class="w-11 h-6 bg-muted peer-focus:outline-hidden rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-0.5 after:left-0.5 after:bg-white after:border-gray-300 after:border after:rounded-full after:h-5 after:w-5 after:transition-transform peer-checked:bg-primary"></div>
          </label>
        </div>

        {#if status.locked_by_config}
          <div class="rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-xs text-amber-800 dark:text-amber-200">
            {t('site.marketing.lockedByConfig')}
          </div>
        {/if}

        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <label for="meta-pixel-id" class="block text-xs font-medium text-foreground mb-1">{t('site.marketing.pixelId')}</label>
            <Input id="meta-pixel-id" type="text" bind:value={pixelId} disabled={status.locked_by_config} placeholder="123456789012345" />
          </div>
          <div>
            <label for="meta-test-code" class="block text-xs font-medium text-foreground mb-1">{t('site.marketing.testEventCode')}</label>
            <Input id="meta-test-code" type="text" bind:value={testEventCode} disabled={status.locked_by_config} placeholder="TEST12345" />
          </div>
        </div>

        <div>
          <label for="meta-access-token" class="block text-xs font-medium text-foreground mb-1">
            {t('site.marketing.accessToken')}
            {#if status.has_access_token && status.access_token_hint}
              <span class="font-mono text-[11px] text-muted-foreground ml-1.5">({status.access_token_hint})</span>
            {/if}
          </label>
          <Input
            id="meta-access-token"
            type="password"
            bind:value={accessToken}
            disabled={status.locked_by_config}
            placeholder={status.has_access_token ? t('site.marketing.tokenKeepPlaceholder') : 'EAAG...'}
          />
          <p class="text-[11px] text-muted-foreground mt-1">{t('site.marketing.tokenHelp')}</p>
        </div>

        <div class="pt-3 border-t border-border flex flex-wrap items-center justify-between gap-3">
          <div class="text-[11px] text-muted-foreground">
            {#if typeof status.outbox_pending === 'number'}
              <span>{t('site.marketing.outboxPending', { count: status.outbox_pending })}</span>
            {/if}
          </div>
          <div class="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              loading={testing}
              disabled={!pixelId.trim() || (!status.has_access_token && !accessToken.trim())}
              onclick={handleTestEvent}
            >
              {t('site.marketing.sendTest')}
            </Button>
            <Button type="submit" disabled={saving || status.locked_by_config} loading={saving}>
              {saving ? t('common.saving') : t('site.marketing.save')}
            </Button>
          </div>
        </div>
      </form>
    {/if}
  {/if}
</div>
