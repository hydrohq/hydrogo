<script lang="ts">
  import { onMount } from 'svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import { brandingStore } from '$lib/stores/branding.svelte';
  import type { ApiResponse } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';

  interface OAuthProviderStatus {
    id: string;
    label: string;
    configured: boolean;
    enabled: boolean;
    callback_url: string;
    member_callback_url: string;
    env_vars: string[];
  }

  let providers = $state<OAuthProviderStatus[]>([]);
  let loading = $state(true);
  let savingId = $state<string | null>(null);
  let errorMessage = $state<string | null>(null);

  async function loadProviders() {
    loading = true;
    errorMessage = null;
    try {
      const res = await api.get<ApiResponse<{ providers: OAuthProviderStatus[] }>>('/api/v1/admin/auth/oauth');
      providers = res?.data?.providers ?? [];
    } catch (err: unknown) {
      errorMessage = err instanceof ApiClientError ? err.message : t('site.auth.loadFailed');
    } finally {
      loading = false;
    }
  }

  async function toggleProvider(provider: OAuthProviderStatus) {
    if (!provider.configured) return;
    const enabling = !provider.enabled;
    const ok = await confirmAction({
      title: enabling
        ? t('site.auth.confirm.enableTitle', { provider: provider.label })
        : t('site.auth.confirm.disableTitle', { provider: provider.label }),
      description: enabling
        ? t('site.auth.confirm.enableDesc', { provider: provider.label })
        : t('site.auth.confirm.disableDesc', { provider: provider.label }),
      confirmLabel: enabling ? t('site.auth.enable') : t('site.auth.disable'),
      cancelLabel: t('common.cancel'),
      variant: enabling ? 'primary' : 'destructive',
    });
    if (!ok) return;
    savingId = provider.id;
    errorMessage = null;
    try {
      const res = await api.put<ApiResponse<{ providers: OAuthProviderStatus[] }>>('/api/v1/admin/auth/oauth', {
        provider: provider.id,
        enabled: !provider.enabled,
      });
      if (res?.data?.providers) {
        providers = res.data.providers;
      }
      await brandingStore.load();
    } catch (err: unknown) {
      errorMessage = err instanceof ApiClientError ? err.message : t('site.auth.toggleFailed');
    } finally {
      savingId = null;
    }
  }

  onMount(() => {
    void loadProviders();
  });
</script>

<div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-5">
  <div>
    <h3 class="text-sm font-semibold text-foreground">{t('site.auth.title')}</h3>
    <p class="text-xs text-muted-foreground mt-0.5">{t('site.auth.help')}</p>
  </div>

  {#if errorMessage}
    <div class="p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs" role="alert">
      {errorMessage}
    </div>
  {/if}

  {#if loading}
    <div class="py-8 text-center text-xs text-muted-foreground">{t('site.auth.loading')}</div>
  {:else}
    <div class="space-y-3">
      {#each providers as p (p.id)}
        <div class="rounded-lg border border-border bg-muted/20 p-4 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-2.5">
              <span class="text-sm font-semibold text-foreground">{p.label}</span>
              {#if p.configured}
                <Badge variant={p.enabled ? 'success' : 'secondary'} class="text-[10px]">
                  {p.enabled ? t('site.auth.enabled') : t('site.auth.disabled')}
                </Badge>
              {:else}
                <Badge variant="outline" class="text-[10px]">{t('site.auth.notConfigured')}</Badge>
              {/if}
            </div>

            {#if p.configured}
              <Button
                variant="outline"
                size="sm"
                loading={savingId === p.id}
                onclick={() => toggleProvider(p)}
              >
                {p.enabled ? t('site.auth.disable') : t('site.auth.enable')}
              </Button>
            {/if}
          </div>

          <div class="grid grid-cols-1 md:grid-cols-2 gap-3 text-[11px]">
            <div>
              <div class="font-medium text-muted-foreground mb-1">{t('site.auth.envVars')}</div>
              <div class="font-mono text-foreground bg-background rounded border border-border px-2.5 py-1.5 space-y-0.5">
                {#each p.env_vars as envVar}
                  <div>{envVar}</div>
                {/each}
              </div>
            </div>
            <div class="space-y-2">
              {#if p.callback_url}
                <div>
                  <div class="font-medium text-muted-foreground mb-1">{t('site.auth.adminCallback')}</div>
                  <div class="font-mono text-foreground bg-background rounded border border-border px-2.5 py-1.5 truncate">
                    {p.callback_url}
                  </div>
                </div>
              {/if}
              {#if p.member_callback_url}
                <div>
                  <div class="font-medium text-muted-foreground mb-1">{t('site.auth.memberCallback')}</div>
                  <div class="font-mono text-foreground bg-background rounded border border-border px-2.5 py-1.5 truncate">
                    {p.member_callback_url}
                  </div>
                </div>
              {/if}
            </div>
          </div>
        </div>
      {/each}
    </div>

    <p class="text-[11px] text-muted-foreground pt-1">{t('site.auth.prodNote')}</p>
  {/if}
</div>
