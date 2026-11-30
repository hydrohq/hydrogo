<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { onMount, onDestroy } from 'svelte';
  import { api } from '$lib/api/client';
  import type { ApiResponse } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import BackupsSecurityTab from './tabs/BackupsSecurityTab.svelte';
  import ServicesTab from './tabs/ServicesTab.svelte';
  import JobsTab from './tabs/JobsTab.svelte';
  import { loadHookServices, type HookService } from './services';
  import { schema } from '$lib/stores/schema.svelte';

  interface SystemInfo {
    version: string;
    go_version: string;
    dialect: string;
    capacity_profile: string;
    dev_mode: boolean;
    safe_mode: boolean;
    modules: Record<string, boolean>;
    public_origin?: string;
    tenancy_enabled?: boolean;
    started_at?: string;
    support?: {
      enabled: boolean;
      agency_name?: string;
      email?: string;
      sla_badge?: string;
    };
  }

  interface HealthStatus {
    ok: boolean;
    checked_at: string;
    error?: string;
  }

  interface DatabaseStats {
    MaxOpenConnections: number;
    OpenConnections: number;
    InUseConnections: number;
    IdleConnections: number;
    WaitCount: number;
    WaitDuration: number;
  }

  interface CacheStats {
    Hits: number;
    Misses: number;
    Loads: number;
    LoadErrors: number;
    Evictions: number;
    Expirations: number;
  }

  interface JobStats {
    Depth: number;
    Leased: number;
    DeadLettered: number;
  }

  interface PathStatsSnapshot {
    Path: string;
    Requests: number;
    Views: number;
    Errors: number;
    AvgMS: number;
    P50MS: number;
    P95MS: number;
    P99MS: number;
    Status2xx: number;
    Status3xx: number;
    Status4xx: number;
    Status5xx: number;
  }

  interface RuntimeMetrics {
    StartedAt?: string;
    Uptime?: number;
    Requests?: number;
    InFlight?: number;
    Views?: number;
    Errors?: number;
    Errors4xx?: number;
    Errors5xx?: number;
    AvgLatencyMS?: number;
    UniqueVisitors?: number;
    Goroutines?: number;
    CPUCount?: number;
    GOMAXPROCS?: number;
    HeapAllocBytes?: number;
    HeapInUseBytes?: number;
    HeapSysBytes?: number;
    HeapObjects?: number;
    Database?: DatabaseStats;
    Cache?: CacheStats;
    Jobs?: JobStats;
    HasDatabase?: boolean;
    WorkerProcessed?: number;
    WorkerFailures?: number;
    WorkerRetries?: number;
    WorkerDeadLetters?: number;
    WorkerConcurrency?: number;
    ReadinessState?: number;
    ReadinessFailures?: number;
    TopPaths?: PathStatsSnapshot[];
  }

  interface UpdateStatus {
    current_version: string;
    latest_version: string;
    update_available: boolean;
    edition: string;
    runtime_mode: 'standalone' | 'cgi' | 'docker';
    can_self_update: boolean;
    reason?: string;
    notes?: string;
    checked_at: string;
  }

  let info = $state<SystemInfo | null>(null);
  let health = $state<HealthStatus | null>(null);
  let metrics = $state<RuntimeMetrics | null>(null);
  let updates = $state<UpdateStatus | null>(null);
  let updating = $state(false);
  let checkingUpdates = $state(false);
  let updateMessage = $state<string | null>(null);
  let updateError = $state<string | null>(null);
  let loading = $state(true);
  let autoRefresh = $state(false);
  let refreshTimer: any = null;
  let activeTab = $state<'overview' | 'updates' | 'memory' | 'database' | 'jobs' | 'paths' | 'backups' | 'services'>('overview');
  let services = $state<HookService[]>([]);

  async function loadData() {
    loading = true;
    if (schema.modules.hooks) void loadHookServices().then((list) => (services = list));
    try {
      const [infoRes, healthRes, metricsRes, updatesRes] = await Promise.allSettled([
        api.get<ApiResponse<SystemInfo>>('/api/v1/admin/system/info'),
        api.get<ApiResponse<HealthStatus>>('/api/v1/admin/system/health'),
        api.get<ApiResponse<RuntimeMetrics>>('/api/v1/admin/system/metrics'),
        api.get<ApiResponse<UpdateStatus>>('/api/v1/admin/system/updates'),
      ]);

      if (infoRes.status === 'fulfilled' && infoRes.value?.data) {
        info = infoRes.value.data;
      }
      if (healthRes.status === 'fulfilled' && healthRes.value?.data) {
        health = healthRes.value.data;
      }
      if (metricsRes.status === 'fulfilled' && metricsRes.value?.data) {
        metrics = metricsRes.value.data;
      }
      if (updatesRes.status === 'fulfilled' && updatesRes.value?.data) {
        updates = updatesRes.value.data;
      }
    } catch (e) {
      console.warn('System telemetry load error:', e);
    } finally {
      loading = false;
    }
  }

  async function checkUpdatesNow() {
    if (checkingUpdates) return;
    checkingUpdates = true;
    updateError = null;
    try {
      const res = await api.get<ApiResponse<UpdateStatus>>('/api/v1/admin/system/updates?refresh=1');
      if (res?.data) {
        updates = res.data;
      }
    } catch (e: any) {
      updateError = e?.message || t('system.updateFailed');
    } finally {
      checkingUpdates = false;
    }
  }

  async function applySelfUpdate() {
    if (!updates?.update_available || !updates?.can_self_update || updating) return;
    updating = true;
    updateError = null;
    updateMessage = t('system.updatingTo', { version: updates.latest_version });
    const targetVersion = updates.latest_version;
    try {
      await api.post('/api/v1/admin/system/updates/apply', { confirm: true });
      for (let i = 0; i < 20; i++) {
        await new Promise((r) => setTimeout(r, 600));
        try {
          const res = await api.get<ApiResponse<SystemInfo>>('/api/v1/admin/system/info');
          if (res?.data?.version === targetVersion) {
            await loadData();
            updateMessage = t('system.updatedTo', { version: targetVersion });
            updating = false;
            return;
          }
        } catch {
          // Server is restarting; keep polling
        }
      }
      await loadData();
      updateMessage = t('system.restartRequested', { version: targetVersion });
    } catch (e: any) {
      updateError = e?.message || t('system.updateFailed');
      updateMessage = null;
    } finally {
      updating = false;
    }
  }

  function formatBytes(bytes?: number): string {
    if (!bytes) return '0 B';
    const mb = bytes / (1024 * 1024);
    if (mb < 1024) return `${mb.toFixed(1)} MB`;
    return `${(mb / 1024).toFixed(2)} GB`;
  }

  function formatDuration(ns?: number): string {
    if (!ns) return '0s';
    const seconds = Math.floor(ns / 1_000_000_000);
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor((seconds % 86400) / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    const secs = seconds % 60;
    if (days > 0) return `${days}d ${hours}h ${minutes}m`;
    if (hours > 0) return `${hours}h ${minutes}m ${secs}s`;
    if (minutes > 0) return `${minutes}m ${secs}s`;
    return `${secs}s`;
  }

  function toggleAutoRefresh() {
    autoRefresh = !autoRefresh;
    if (autoRefresh) {
      refreshTimer = setInterval(loadData, 5000);
    } else {
      if (refreshTimer) clearInterval(refreshTimer);
    }
  }

  onMount(() => {
    loadData();
  });

  onDestroy(() => {
    if (refreshTimer) clearInterval(refreshTimer);
  });
</script>

<div class="flex flex-1 flex-col">
  <div class="@container/main flex flex-1 flex-col gap-4 w-full">
    <!-- Header -->
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-border pb-4">
      <div>
        <h2 class="text-xl font-semibold tracking-tight text-foreground">{t('system.title')}</h2>
        <p class="text-xs text-muted-foreground mt-0.5">{t('system.subtitle')}</p>
      </div>

      <div class="flex items-center gap-2">
        <button
          type="button"
          onclick={toggleAutoRefresh}
          class="h-8 px-2.5 rounded-md border text-xs font-medium inline-flex items-center gap-1.5 transition-colors cursor-pointer {autoRefresh ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-600 dark:text-emerald-400' : 'border-input bg-background hover:bg-accent text-muted-foreground'}"
        >
          <span class="size-2 rounded-full {autoRefresh ? 'bg-emerald-500 animate-ping' : 'bg-muted-foreground'}"></span>
          <span>{autoRefresh ? t('system.live') : t('system.autoRefresh')}</span>
        </button>

        <Button variant="outline" onclick={loadData} disabled={loading}>
          <svg class="size-3.5 mr-1.5 {loading ? 'animate-spin' : ''}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M21 12a9 9 0 0 0-9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"></path>
            <path d="M3 3v5h5"></path>
            <path d="M3 12a9 9 0 0 0 9 9 9.75 9.75 0 0 0 6.74-2.74L21 16"></path>
            <path d="M16 21h5v-5"></path>
          </svg>
          {t('system.refresh')}
        </Button>
      </div>
    </div>

    <!-- Quick Metric Cards -->
    <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
      <!-- Card 1: Engine Health & Uptime -->
      <div class="rounded-xl border border-border bg-card p-4 shadow-xs space-y-2">
        <div class="flex items-center justify-between text-xs text-muted-foreground">
          <span class="font-medium">{t('system.engineStatus')}</span>
          <span class="size-2 rounded-full {health?.ok ? 'bg-emerald-500' : 'bg-destructive'}"></span>
        </div>
        <div class="flex items-baseline gap-2">
          <span class="text-2xl font-bold tracking-tight text-foreground">
            {health?.ok ? t('system.healthy') : t('system.degraded')}
          </span>
          <span class="text-xs font-mono text-muted-foreground capitalize">
            {info?.dialect || 'sqlite'}
          </span>
        </div>
        <p class="text-[11px] text-muted-foreground">
          {t('system.uptime')}: <span class="font-mono text-foreground font-medium">{formatDuration(metrics?.Uptime)}</span>
        </p>
      </div>

      <!-- Card 2: Memory Heap -->
      <div class="rounded-xl border border-border bg-card p-4 shadow-xs space-y-2">
        <div class="flex items-center justify-between text-xs text-muted-foreground">
          <span class="font-medium">{t('system.memoryAlloc')}</span>
          <span class="font-mono text-[10px]">{t('system.objects', { count: metrics?.HeapObjects?.toLocaleString() || 0 })}</span>
        </div>
        <div class="flex items-baseline gap-2">
          <span class="text-2xl font-bold tracking-tight text-foreground font-mono">
            {formatBytes(metrics?.HeapAllocBytes)}
          </span>
          <span class="text-xs text-muted-foreground font-mono">
            / {t('system.sys', { size: formatBytes(metrics?.HeapSysBytes) })}
          </span>
        </div>
        <p class="text-[11px] text-muted-foreground">
          {t('system.inUse')}: <span class="font-mono text-foreground font-medium">{formatBytes(metrics?.HeapInUseBytes)}</span>
        </p>
      </div>

      <!-- Card 3: Concurrency & Threads -->
      <div class="rounded-xl border border-border bg-card p-4 shadow-xs space-y-2">
        <div class="flex items-center justify-between text-xs text-muted-foreground">
          <span class="font-medium">{t('system.concurrency')}</span>
          <span class="font-mono text-[10px]">{t('system.cpuCores', { count: metrics?.CPUCount || 1 })}</span>
        </div>
        <div class="flex items-baseline gap-2">
          <span class="text-2xl font-bold tracking-tight text-foreground font-mono">
            {metrics?.Goroutines || 0}
          </span>
          <span class="text-xs text-muted-foreground">{t('system.goroutines')}</span>
        </div>
        <p class="text-[11px] text-muted-foreground">
          GOMAXPROCS: <span class="font-mono text-foreground font-medium">{metrics?.GOMAXPROCS || 1}</span>
        </p>
      </div>

      <!-- Card 4: HTTP Latency & Throughput -->
      <div class="rounded-xl border border-border bg-card p-4 shadow-xs space-y-2">
        <div class="flex items-center justify-between text-xs text-muted-foreground">
          <span class="font-medium">{t('system.throughput')}</span>
          <span class="font-mono text-[10px]">{t('system.inFlight', { count: metrics?.InFlight || 0 })}</span>
        </div>
        <div class="flex items-baseline gap-2">
          <span class="text-2xl font-bold tracking-tight text-foreground font-mono">
            {metrics?.Requests?.toLocaleString() || 0}
          </span>
          <span class="text-xs text-muted-foreground font-mono">
            {t('system.avgLatency', { ms: metrics?.AvgLatencyMS || 0 })}
          </span>
        </div>
        <div class="flex items-center justify-between text-[11px] text-muted-foreground pt-0.5">
          <span>{t('system.errors')}:</span>
          <div class="font-mono flex items-center gap-1.5 text-[11px]">
            <span class={metrics?.Errors5xx ? 'text-destructive font-semibold' : 'text-emerald-600 dark:text-emerald-400 font-medium'}>
              5xx: {metrics?.Errors5xx || 0}
            </span>
            <span class="text-muted-foreground/60">·</span>
            <span class="text-muted-foreground">
              4xx: {metrics?.Errors4xx ?? metrics?.Errors ?? 0}
            </span>
          </div>
        </div>
      </div>
    </div>

    <!-- Navigation Tabs -->
    <div class="flex items-center gap-1 border-b border-border overflow-x-auto pb-px">
      <button
        type="button"
        onclick={() => (activeTab = 'overview')}
        class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'overview' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('system.tab.overview')}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'updates')}
        class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer inline-flex items-center gap-1.5 {activeTab === 'updates' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        <span>{t('system.tab.updates')}</span>
        {#if updates?.update_available}
          <span class="size-2 rounded-full bg-amber-500"></span>
        {/if}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'memory')}
        class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'memory' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('system.tab.memory')}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'database')}
        class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'database' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('system.tab.database')}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'jobs')}
        class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'jobs' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('system.tab.workers')}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'paths')}
        class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'paths' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('system.tab.paths', { count: metrics?.TopPaths?.length || 0 })}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'backups')}
        class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'backups' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('system.tab.backups')}
      </button>
      {#if services.length > 0}
        <button
          type="button"
          onclick={() => (activeTab = 'services')}
          class="px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'services' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
        >
          {t('system.tab.services', { count: services.length })}
        </button>
      {/if}
    </div>

    <!-- Tab 1: Engine Overview -->
    {#if activeTab === 'overview'}
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <!-- Configuration Card -->
        <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-4">
          <h3 class="text-sm font-semibold text-foreground">{t('system.server')}</h3>
          <div class="divide-y divide-border/60 text-xs">
            <div class="py-2.5 flex items-center justify-between gap-2">
              <span class="text-muted-foreground">{t('system.coreVersion')}</span>
              <div class="flex items-center gap-2 flex-wrap justify-end">
                <span class="font-mono font-medium text-foreground">{info?.version || 'dev'}</span>
                {#if updates?.runtime_mode}
                  <Badge variant="outline" class="font-mono text-[10px] uppercase">{updates.runtime_mode}</Badge>
                {/if}
                {#if updates?.update_available}
                  <Badge variant="warning" class="font-mono text-[10px]">{updates.latest_version}</Badge>
                  {#if updates.can_self_update}
                    <Button size="sm" variant="primary" class="h-6 px-2.5 text-[11px] cursor-pointer" disabled={updating} onclick={applySelfUpdate}>
                      {updating ? t('system.updating') : t('system.updateTo', { version: updates.latest_version })}
                    </Button>
                  {/if}
                {:else if updates}
                  <Badge variant="outline" class="text-[10px] text-emerald-600 dark:text-emerald-400 border-emerald-500/30">{t('system.upToDate')}</Badge>
                {/if}
                <button
                  type="button"
                  onclick={() => (activeTab = 'updates')}
                  class="text-[11px] font-medium text-primary hover:underline cursor-pointer"
                >
                  {t('system.updates.viewTab')}
                </button>
              </div>
            </div>
            {#if updates?.update_available && updates.notes}
              <div class="py-2.5 space-y-1.5">
                <div class="text-[11px] font-semibold text-foreground">{t('system.changelog')} ({updates.latest_version})</div>
                <div class="rounded-lg border border-border/70 bg-muted/40 p-2.5 text-[11px] text-muted-foreground whitespace-pre-wrap leading-relaxed max-h-40 overflow-y-auto">{updates.notes}</div>
              </div>
            {/if}
            {#if updates?.update_available && !updates.can_self_update && updates.reason}
              <div class="py-2 text-[11px] text-amber-600 dark:text-amber-400">{updates.reason}</div>
            {/if}
            {#if updateMessage}
              <div class="py-2 text-[11px] text-emerald-600 dark:text-emerald-400 font-medium">{updateMessage}</div>
            {/if}
            {#if updateError}
              <div class="py-2 text-[11px] text-destructive font-medium">{updateError}</div>
            {/if}
            <div class="py-2.5 flex justify-between">
              <span class="text-muted-foreground">{t('system.goVersion')}</span>
              <span class="font-mono text-foreground">{info?.go_version || 'go1.24'}</span>
            </div>
            <div class="py-2.5 flex justify-between">
              <span class="text-muted-foreground">{t('system.dialect')}</span>
              <Badge variant="outline" class="font-mono text-[10px] uppercase">{info?.dialect || 'sqlite'}</Badge>
            </div>
            <div class="py-2.5 flex justify-between">
              <span class="text-muted-foreground">{t('system.capacity')}</span>
              <span class="font-mono text-foreground capitalize">{info?.capacity_profile || 'standard'}</span>
            </div>
            <div class="py-2.5 flex justify-between">
              <span class="text-muted-foreground">{t('system.devMode')}</span>
              <Badge variant={info?.dev_mode ? 'primary' : 'outline'}>{info?.dev_mode ? t('common.enabled') : t('common.disabled')}</Badge>
            </div>
            <div class="py-2.5 flex justify-between">
              <span class="text-muted-foreground">{t('system.safeMode')}</span>
              <span class="font-medium text-foreground">{info?.safe_mode ? t('common.active') : t('system.inactive')}</span>
            </div>
          </div>
        </div>

        <!-- Modules Card -->
        <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-4">
          <h3 class="text-sm font-semibold text-foreground">{t('system.modules')}</h3>
          <p class="text-xs text-muted-foreground">{t('system.modulesHelp')}</p>
          <div class="flex flex-wrap gap-2 pt-2">
            {#if info?.modules}
              {#each Object.entries(info.modules) as [mod, enabled]}
                {#if enabled}
                  <span class="px-2.5 py-1 rounded-md bg-muted border border-border text-xs font-mono text-foreground flex items-center gap-1.5">
                    <span class="size-1.5 rounded-full bg-emerald-500"></span>
                    {mod}
                  </span>
                {/if}
              {/each}
            {:else}
              <span class="text-xs text-muted-foreground">{t('system.modulesLoading')}</span>
            {/if}
          </div>
        </div>
      </div>

    <!-- Tab 2: Memory & Runtime -->
    {:else if activeTab === 'memory'}
      <div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-6">
        <div>
          <h3 class="text-sm font-semibold text-foreground">{t('system.heap')}</h3>
          <p class="text-xs text-muted-foreground mt-0.5">{t('system.heapHelp')}</p>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div class="p-4 rounded-lg border border-border bg-muted/20 space-y-1">
            <span class="text-xs text-muted-foreground block">{t('system.heapAlloc')}</span>
            <span class="text-xl font-bold font-mono text-foreground">{formatBytes(metrics?.HeapAllocBytes)}</span>
          </div>
          <div class="p-4 rounded-lg border border-border bg-muted/20 space-y-1">
            <span class="text-xs text-muted-foreground block">{t('system.heapInUse')}</span>
            <span class="text-xl font-bold font-mono text-foreground">{formatBytes(metrics?.HeapInUseBytes)}</span>
          </div>
          <div class="p-4 rounded-lg border border-border bg-muted/20 space-y-1">
            <span class="text-xs text-muted-foreground block">{t('system.heapSys')}</span>
            <span class="text-xl font-bold font-mono text-foreground">{formatBytes(metrics?.HeapSysBytes)}</span>
          </div>
        </div>

        <div class="p-4 rounded-lg border border-border bg-muted/10 flex items-center justify-between text-xs">
          <div>
            <span class="font-semibold text-foreground block">{t('system.gcObjects')}</span>
            <span class="text-muted-foreground block mt-0.5">{t('system.gcHelp')}</span>
          </div>
          <span class="text-base font-bold font-mono text-foreground">{metrics?.HeapObjects?.toLocaleString() || 0}</span>
        </div>
      </div>

    <!-- Tab 3: Database & Cache -->
    {:else if activeTab === 'database'}
      <div class="space-y-4">
        <!-- Database Pool -->
        <div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-4">
          <h3 class="text-sm font-semibold text-foreground">{t('system.pool', { dialect: info?.dialect || 'SQLite' })}</h3>
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-4">
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.poolInUse')}</span>
              <span class="text-lg font-bold font-mono text-foreground">{metrics?.Database?.InUseConnections || 0}</span>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.poolIdle')}</span>
              <span class="text-lg font-bold font-mono text-foreground">{metrics?.Database?.IdleConnections || 0}</span>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.poolMax')}</span>
              <span class="text-lg font-bold font-mono text-foreground">{metrics?.Database?.MaxOpenConnections || t('system.default')}</span>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.lockWait')}</span>
              <span class="text-lg font-bold font-mono text-foreground">{metrics?.Database?.WaitCount || 0}</span>
            </div>
          </div>
        </div>

        <!-- Cache -->
        <div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-4">
          <h3 class="text-sm font-semibold text-foreground">{t('system.cache')}</h3>
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-4">
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.cacheHits')}</span>
              <span class="text-lg font-bold font-mono text-emerald-600 dark:text-emerald-400">{metrics?.Cache?.Hits || 0}</span>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.cacheMisses')}</span>
              <span class="text-lg font-bold font-mono text-foreground">{metrics?.Cache?.Misses || 0}</span>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.evictions')}</span>
              <span class="text-lg font-bold font-mono text-foreground">{metrics?.Cache?.Evictions || 0}</span>
            </div>
            <div class="p-3 rounded-lg border border-border bg-muted/20">
              <span class="text-[11px] text-muted-foreground block">{t('system.loads')}</span>
              <span class="text-lg font-bold font-mono text-foreground">{metrics?.Cache?.Loads || 0}</span>
            </div>
          </div>
        </div>
      </div>

    <!-- Tab 4: Async Workers & Jobs -->
    {:else if activeTab === 'jobs'}
      <div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-4">
        <h3 class="text-sm font-semibold text-foreground">{t('system.queue')}</h3>
        <div class="grid grid-cols-2 sm:grid-cols-4 gap-4">
          <div class="p-3 rounded-lg border border-border bg-muted/20">
            <span class="text-[11px] text-muted-foreground block">{t('system.queueDepth')}</span>
            <span class="text-lg font-bold font-mono text-foreground">{metrics?.Jobs?.Depth || 0}</span>
          </div>
          <div class="p-3 rounded-lg border border-border bg-muted/20">
            <span class="text-[11px] text-muted-foreground block">{t('system.leased')}</span>
            <span class="text-lg font-bold font-mono text-primary">{metrics?.Jobs?.Leased || 0}</span>
          </div>
          <div class="p-3 rounded-lg border border-border bg-muted/20">
            <span class="text-[11px] text-muted-foreground block">{t('system.dead')}</span>
            <span class="text-lg font-bold font-mono text-destructive">{metrics?.Jobs?.DeadLettered || 0}</span>
          </div>
          <div class="p-3 rounded-lg border border-border bg-muted/20">
            <span class="text-[11px] text-muted-foreground block">{t('system.processed')}</span>
            <span class="text-lg font-bold font-mono text-foreground">{metrics?.WorkerProcessed || 0}</span>
          </div>
        </div>
      </div>

      <JobsTab />

    <!-- Tab 5: Monitored Paths -->
    {:else if activeTab === 'paths'}
      <div class="rounded-xl border border-border bg-card overflow-hidden shadow-xs">
        <div class="p-4 border-b border-border">
          <h3 class="text-sm font-semibold text-foreground">{t('system.topPaths')}</h3>
        </div>
        <div class="divide-y divide-border">
          {#if !metrics?.TopPaths || metrics.TopPaths.length === 0}
            <div class="p-8 text-center text-xs text-muted-foreground">
              {t('system.noPaths')}
            </div>
          {:else}
            {#each metrics.TopPaths as p}
              <div class="p-4 flex items-center justify-between gap-4 hover:bg-muted/30 transition-colors">
                <div class="grid text-left min-w-0">
                  <span class="font-mono text-xs font-semibold text-foreground truncate">{p.Path}</span>
                  <span class="text-[11px] text-muted-foreground mt-0.5 font-mono">
                    {t('system.pathStats', { requests: p.Requests, avg: p.AvgMS, p95: p.P95MS })}
                  </span>
                </div>
                <div class="flex items-center gap-2 font-mono text-xs">
                  <span class="text-emerald-600 dark:text-emerald-400">{p.Status2xx} 2xx</span>
                  {#if p.Errors > 0}
                    <span class="text-destructive font-semibold">{t('system.pathErr', { count: p.Errors })}</span>
                  {/if}
                </div>
              </div>
            {/each}
          {/if}
        </div>
      </div>
    {:else if activeTab === 'backups'}
      <BackupsSecurityTab />
    {:else if activeTab === 'services'}
      <ServicesTab {services} />
    {:else if activeTab === 'updates'}
      <div class="space-y-4">
        <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-4">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-border/60 pb-4">
            <div>
              <h3 class="text-sm font-semibold text-foreground">{t('system.updates.title')}</h3>
              <p class="text-xs text-muted-foreground mt-0.5">{t('system.updates.subtitle')}</p>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <Button size="sm" variant="outline" onclick={checkUpdatesNow} disabled={checkingUpdates || updating}>
                {checkingUpdates ? t('system.updates.checking') : t('system.updates.checkNow')}
              </Button>
              {#if updates?.update_available && updates?.can_self_update}
                <Button size="sm" variant="primary" onclick={applySelfUpdate} disabled={updating}>
                  {updating ? t('system.updating') : t('system.updateTo', { version: updates.latest_version })}
                </Button>
              {/if}
            </div>
          </div>

          <div class="grid grid-cols-2 sm:grid-cols-5 gap-3 text-xs">
            <div class="rounded-lg border border-border/60 bg-muted/30 p-3">
              <div class="text-[11px] text-muted-foreground">{t('system.coreVersion')}</div>
              <div class="font-mono font-semibold text-foreground mt-1">{updates?.current_version || info?.version || 'dev'}</div>
            </div>
            <div class="rounded-lg border border-border/60 bg-muted/30 p-3">
              <div class="text-[11px] text-muted-foreground">{t('system.updates.latestVersion')}</div>
              <div class="font-mono font-semibold text-foreground mt-1">{updates?.latest_version || info?.version || '-'}</div>
            </div>
            <div class="rounded-lg border border-border/60 bg-muted/30 p-3">
              <div class="text-[11px] text-muted-foreground">{t('system.updates.edition')}</div>
              <div class="font-mono font-semibold text-foreground mt-1">{updates?.edition || '-'}</div>
            </div>
            <div class="rounded-lg border border-border/60 bg-muted/30 p-3">
              <div class="text-[11px] text-muted-foreground">{t('system.updates.runtime')}</div>
              <div class="font-mono font-semibold text-foreground uppercase mt-1">{updates?.runtime_mode || '-'}</div>
            </div>
            <div class="rounded-lg border border-border/60 bg-muted/30 p-3">
              <div class="text-[11px] text-muted-foreground">{t('system.updates.lastChecked')}</div>
              <div class="font-mono text-[11px] text-foreground mt-1 truncate" title={updates?.checked_at || ''}>{updates?.checked_at ? new Date(updates.checked_at).toLocaleString() : '-'}</div>
            </div>
          </div>

          {#if updateMessage}
            <div class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300 font-medium">{updateMessage}</div>
          {/if}
          {#if updateError}
            <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive font-medium">{updateError}</div>
          {/if}
          {#if updates?.reason}
            <div class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">{updates.reason}</div>
          {/if}

          <div class="space-y-2 pt-1">
            <div class="flex items-center justify-between">
              <h4 class="text-xs font-semibold text-foreground">
                {updates?.update_available ? t('system.updates.availableTitle', { version: updates.latest_version }) : t('system.updates.upToDateMessage')}
              </h4>
              {#if updates?.notes}
                <Badge variant="outline" class="text-[10px]">{t('system.changelog')}</Badge>
              {/if}
            </div>
            <div class="rounded-lg border border-border bg-muted/30 p-4 text-xs text-muted-foreground whitespace-pre-wrap leading-relaxed min-h-24 max-h-96 overflow-y-auto">
              {updates?.notes || t('system.updates.noNotes')}
            </div>
          </div>
        </div>
      </div>
    {/if}
  </div>
</div>
