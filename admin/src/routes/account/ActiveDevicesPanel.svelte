<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import type { ApiResponse } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import { i18n, t } from '$lib/i18n/index.svelte';

  export interface MobileDeviceSession {
    device_id: string;
    device_name: string;
    platform: string;
    created_at: string;
    last_used_at: string;
    is_current: boolean;
  }

  let { userId = '' }: { userId?: string } = $props();

  let devices = $state<MobileDeviceSession[]>([]);
  let loading = $state(true);
  let workingId = $state<string | null>(null);
  let revokingAll = $state(false);
  let statusMsg = $state<string | null>(null);
  let errorMsg = $state<string | null>(null);

  const isAdminTarget = $derived(Boolean(userId));
  const listUrl = $derived(
    isAdminTarget
      ? `/api/v1/admin/users/${encodeURIComponent(userId)}/devices`
      : '/api/v1/admin/account/devices',
  );

  export async function reload() {
    loading = true;
    errorMsg = null;
    try {
      const res = await api.get<ApiResponse<{ devices?: MobileDeviceSession[] } | MobileDeviceSession[]>>(listUrl);
      const raw = res?.data;
      if (raw && !Array.isArray(raw) && Array.isArray(raw.devices)) {
        devices = raw.devices;
      } else if (Array.isArray(raw)) {
        devices = raw;
      } else {
        devices = [];
      }
    } catch (err: any) {
      errorMsg = err?.message || t('account.loadingDevices');
      devices = [];
    } finally {
      loading = false;
    }
  }

  async function revokeDevice(deviceId: string, deviceName = deviceId) {
    const ok = await confirmAction({
      title: t('account.confirm.revokeDeviceTitle'),
      description: t('account.confirm.revokeDeviceDesc', { name: deviceName }),
      confirmLabel: t('account.revoke'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    workingId = deviceId;
    statusMsg = null;
    errorMsg = null;
    try {
      const endpoint = isAdminTarget
        ? `/api/v1/admin/users/${encodeURIComponent(userId)}/devices/${encodeURIComponent(deviceId)}`
        : `/api/v1/admin/account/devices/${encodeURIComponent(deviceId)}`;
      await api.delete(endpoint);
      statusMsg = t('account.deviceRevoked');
      await reload();
    } catch (err: any) {
      errorMsg = err?.message || 'Failed to revoke device';
    } finally {
      workingId = null;
    }
  }

  async function revokeAllDevices() {
    const ok = await confirmAction({
      title: t('account.confirm.revokeAllDevicesTitle'),
      description: t('account.confirm.revokeAllDevicesDesc'),
      confirmLabel: t('account.revokeAllDevices'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    revokingAll = true;
    statusMsg = null;
    errorMsg = null;
    try {
      await api.post('/api/v1/admin/account/devices/revoke-all', {});
      statusMsg = t('account.allDevicesRevoked');
      await reload();
    } catch (err: any) {
      errorMsg = err?.message || 'Failed to revoke devices';
    } finally {
      revokingAll = false;
    }
  }

  onMount(() => {
    void reload();
  });
</script>

<div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-4">
  <div class="flex items-center justify-between gap-3">
    <div>
      <h3 class="text-sm font-semibold text-foreground">{t('account.mobileDevices')}</h3>
      <p class="text-xs text-muted-foreground mt-0.5">{t('account.mobileDevicesHelp')}</p>
    </div>
    {#if !isAdminTarget}
      <Button
        variant="outline"
        size="sm"
        onclick={revokeAllDevices}
        disabled={revokingAll || devices.length === 0}
      >
        {t('account.revokeAllDevices')}
      </Button>
    {/if}
  </div>

  {#if statusMsg}
    <div class="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-600 dark:text-emerald-400 text-xs">
      {statusMsg}
    </div>
  {/if}
  {#if errorMsg}
    <div class="p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs">
      {errorMsg}
    </div>
  {/if}

  <div class="divide-y divide-border border border-border rounded-lg overflow-hidden">
    {#if loading}
      <div class="p-6 text-center text-xs text-muted-foreground">{t('account.loadingDevices')}</div>
    {:else if devices.length === 0}
      <div class="p-6 text-center text-xs text-muted-foreground">{t('account.noMobileDevices')}</div>
    {:else}
      {#each devices as dev (dev.device_id)}
        <div class="p-4 flex items-center justify-between gap-4 bg-card hover:bg-muted/30 transition-colors">
          <div class="flex items-center gap-3 min-w-0">
            <div class="size-8 rounded-lg bg-muted flex items-center justify-center text-muted-foreground shrink-0">
              <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">
                <rect x="6" y="2" width="12" height="20" rx="2"></rect>
                <path d="M11 18h2"></path>
              </svg>
            </div>
            <div class="grid text-left leading-tight min-w-0">
              <div class="flex items-center gap-2">
                <span class="text-xs font-semibold text-foreground truncate">{dev.device_name || dev.device_id}</span>
                {#if dev.platform}
                  <Badge variant="outline" size="sm" class="text-[10px] uppercase">{dev.platform}</Badge>
                {/if}
                {#if dev.is_current}
                  <Badge variant="outline" size="sm" class="text-[10px] bg-primary/10 text-primary border-primary/20">{t('account.thisDevice')}</Badge>
                {/if}
              </div>
              <span class="text-[11px] text-muted-foreground font-mono mt-0.5 truncate">
                {dev.device_id} • {t('account.lastActive', { time: dev.last_used_at ? new Date(dev.last_used_at).toLocaleString(i18n.locale) : t('account.justNow') })}
              </span>
            </div>
          </div>
          <Button
            variant="danger"
            size="sm"
            disabled={workingId === dev.device_id}
            onclick={() => revokeDevice(dev.device_id, dev.device_name || dev.device_id)}
          >
            {t('account.revoke')}
          </Button>
        </div>
      {/each}
    {/if}
  </div>
</div>
