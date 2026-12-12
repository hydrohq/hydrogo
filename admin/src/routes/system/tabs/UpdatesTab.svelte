<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';

  export interface UpdateStatus {
    current_version: string;
    latest_version: string;
    update_available: boolean;
    release_track?: 'stable' | 'beta' | 'alpha';
    manifest_track?: 'stable' | 'beta' | 'alpha';
    edition: string;
    custom_build?: boolean;
    built_plugins?: string[];
    built_go_version?: string;
    rebuild_command?: string;
    runtime_mode: 'standalone' | 'cgi' | 'docker';
    can_self_update: boolean;
    auto_update_allowed?: boolean;
    change_type?: string;
    min_upgrade_from?: string;
    min_go_version?: string;
    upgrade_steps?: string[];
    breaking_changes?: string[];
    requires_backup?: boolean;
    requires_migration?: boolean;
    reason?: string;
    notes?: string;
    checked_at: string;
  }

  export interface AutoUpdatePolicy {
    channel: 'off' | 'patch' | 'minor';
    release_track?: 'stable' | 'beta' | 'alpha';
    window_start_hour: number;
    window_end_hour: number;
    env_locked: boolean;
    track_env_locked?: boolean;
    last_attempt_at?: string;
    last_attempt_version?: string;
    last_outcome?: string;
    last_error?: string;
    last_applied_version?: string;
  }

  export interface TelemetryState {
    state: 'pending' | 'enabled' | 'disabled';
    enabled: boolean;
    env_locked: boolean;
    endpoint: string;
    deleted_past?: boolean;
    preview_payload: Record<string, string>;
  }

  interface Props {
    currentVersion: string;
    updates: UpdateStatus | null;
    updating: boolean;
    checkingUpdates: boolean;
    updateMessage: string | null;
    updateError: string | null;
    autoUpdatePolicy: AutoUpdatePolicy | null;
    savingPolicy: boolean;
    policyMessage: string | null;
    policyError: string | null;
    telemetry: TelemetryState | null;
    telemetryBusy: boolean;
    telemetryMessage: string | null;
    telemetryError: string | null;
    onCheckUpdates: () => void;
    onApplyUpdate: () => void;
    onSaveAutoUpdatePolicy: (channel: 'off' | 'patch' | 'minor', releaseTrack: 'stable' | 'beta' | 'alpha', startHour: number, endHour: number) => void;
    onSaveTelemetry: (enabled: boolean, deletePast?: boolean) => void;
  }

  let {
    currentVersion,
    updates,
    updating,
    checkingUpdates,
    updateMessage,
    updateError,
    autoUpdatePolicy,
    savingPolicy,
    policyMessage,
    policyError,
    telemetry,
    telemetryBusy,
    telemetryMessage,
    telemetryError,
    onCheckUpdates,
    onApplyUpdate,
    onSaveAutoUpdatePolicy,
    onSaveTelemetry,
  }: Props = $props();

  let selectedChannel = $state<'off' | 'patch' | 'minor'>('off');
  let selectedTrack = $state<'stable' | 'beta' | 'alpha'>('stable');
  let selectedStartHour = $state(3);
  let selectedEndHour = $state(5);
  let copiedRebuild = $state(false);

  $effect(() => {
    if (autoUpdatePolicy) {
      selectedChannel = autoUpdatePolicy.channel || 'off';
      selectedTrack = autoUpdatePolicy.release_track || 'stable';
      selectedStartHour = autoUpdatePolicy.window_start_hour ?? 3;
      selectedEndHour = autoUpdatePolicy.window_end_hour ?? 5;
    }
  });

  function copyRebuildCommand(cmd: string) {
    if (!cmd || typeof navigator === 'undefined' || !navigator.clipboard) return;
    void navigator.clipboard.writeText(cmd).then(() => {
      copiedRebuild = true;
      setTimeout(() => (copiedRebuild = false), 2000);
    });
  }

  const hours = Array.from({ length: 24 }, (_, i) => i);
  const runtimeUnsupported = $derived(
    updates !== null && !updates.can_self_update && updates.runtime_mode !== 'standalone',
  );
  const policyLocked = $derived(Boolean(autoUpdatePolicy?.env_locked) || runtimeUnsupported);

  function outcomeLabel(outcome?: string): string {
    if (outcome === 'applied') return t('system.autoUpdate.outcomeApplied');
    if (outcome === 'rolled_back') return t('system.autoUpdate.outcomeRolledBack');
    if (outcome === 'failed') return t('system.autoUpdate.outcomeFailed');
    return outcome || '';
  }
</script>

<div class="space-y-4">
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-border/60 pb-4">
      <div>
        <h3 class="text-sm font-semibold text-foreground">{t('system.updates.title')}</h3>
        <p class="text-xs text-muted-foreground mt-0.5">{t('system.updates.subtitle')}</p>
      </div>
      <div class="flex items-center gap-2 shrink-0">
        <Button size="sm" variant="outline" onclick={onCheckUpdates} disabled={checkingUpdates || updating}>
          {checkingUpdates ? t('system.updates.checking') : t('system.updates.checkNow')}
        </Button>
        {#if updates?.update_available && updates?.can_self_update}
          <Button size="sm" variant="primary" onclick={onApplyUpdate} disabled={updating}>
            {updating ? t('system.updating') : t('system.updateTo', { version: updates.latest_version })}
          </Button>
        {/if}
      </div>
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-5 gap-3 text-xs">
      <div class="rounded-lg border border-border/60 bg-muted/30 p-3">
        <div class="text-[11px] text-muted-foreground">{t('system.coreVersion')}</div>
        <div class="font-mono font-semibold text-foreground mt-1">{updates?.current_version || currentVersion || 'dev'}</div>
      </div>
      <div class="rounded-lg border border-border/60 bg-muted/30 p-3">
        <div class="text-[11px] text-muted-foreground">{t('system.updates.latestVersion')}</div>
        <div class="font-mono font-semibold text-foreground mt-1">{updates?.latest_version || currentVersion || '-'}</div>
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

    {#if updates?.custom_build}
      <div class="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3.5 space-y-2 text-xs">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-semibold text-amber-800 dark:text-amber-300">{t('system.updates.customBuildTitle')}</span>
          {#if updates.built_go_version}
            <Badge variant="outline" class="font-mono text-[10px]">{t('system.updates.builtGoVersion')}: {updates.built_go_version}</Badge>
          {/if}
        </div>
        <p class="text-amber-700 dark:text-amber-300/90 leading-relaxed">{t('system.updates.customBuildBody')}</p>
        {#if updates.built_plugins?.length}
          <div class="space-y-1">
            <div class="text-[11px] font-medium text-foreground">{t('system.updates.compiledPlugins')}</div>
            <div class="flex flex-wrap gap-1.5">
              {#each updates.built_plugins as plugin}
                <Badge variant="secondary" class="font-mono text-[10px]">{plugin}</Badge>
              {/each}
            </div>
          </div>
        {/if}
        {#if updates.rebuild_command}
          <div class="space-y-1">
            <div class="text-[11px] font-medium text-foreground">{t('system.updates.rebuildCommand')}</div>
            <div class="flex items-center gap-2 rounded-md border border-border bg-background/80 px-2.5 py-1.5 font-mono text-[11px] text-foreground">
              <code class="flex-1 overflow-x-auto whitespace-nowrap">{updates.rebuild_command}</code>
              <button
                type="button"
                onclick={() => copyRebuildCommand(updates?.rebuild_command ?? '')}
                class="shrink-0 rounded px-2 py-0.5 text-[10px] font-sans font-medium bg-muted hover:bg-muted/80 text-foreground cursor-pointer"
              >
                {copiedRebuild ? t('system.updates.copiedCommand') : t('system.updates.copyCommand')}
              </button>
            </div>
          </div>
        {/if}
      </div>
    {/if}

    {#if updates?.min_go_version || updates?.requires_backup || updates?.upgrade_steps?.length || updates?.breaking_changes?.length}
      <div class="rounded-lg border border-border bg-muted/20 p-3.5 space-y-2 text-xs">
        <div class="flex flex-wrap items-center gap-2">
          <span class="font-semibold text-foreground">{t('system.updates.upgradeChecklist')}</span>
          {#if updates?.min_go_version}
            <Badge variant="outline" class="font-mono text-[10px]">{t('system.updates.minGoVersion', { version: updates.min_go_version })}</Badge>
          {/if}
        </div>
        {#if updates?.requires_backup}
          <p class="text-[11px] text-muted-foreground">{t('system.updates.requiresBackup')}</p>
        {/if}
        {#if updates?.breaking_changes?.length}
          <div class="space-y-1">
            <div class="text-[11px] font-semibold text-destructive">{t('system.updates.breakingChanges')}</div>
            <ul class="list-disc pl-4 space-y-0.5 text-destructive/90">
              {#each updates.breaking_changes as item}
                <li>{item}</li>
              {/each}
            </ul>
          </div>
        {/if}
        {#if updates?.upgrade_steps?.length}
          <ol class="list-decimal pl-4 space-y-0.5 text-muted-foreground">
            {#each updates.upgrade_steps as step}
              <li>{step}</li>
            {/each}
          </ol>
        {/if}
      </div>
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

  <!-- Unattended Auto-Update Policy Card -->
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-start justify-between gap-3 border-b border-border/60 pb-4">
      <div class="space-y-1">
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="text-sm font-semibold text-foreground">{t('system.autoUpdate.title')}</h3>
          {#if autoUpdatePolicy?.last_outcome}
            <Badge
              variant="outline"
              class="text-[10px] {autoUpdatePolicy.last_outcome === 'applied'
                ? 'text-emerald-600 dark:text-emerald-400 border-emerald-500/30'
                : 'text-amber-600 dark:text-amber-400 border-amber-500/30'}"
            >
              {t('system.autoUpdate.lastOutcome', { outcome: outcomeLabel(autoUpdatePolicy.last_outcome) })}
            </Badge>
          {/if}
        </div>
        <p class="text-xs text-muted-foreground leading-relaxed">{t('system.autoUpdate.subtitle')}</p>
        <p class="text-[11px] text-muted-foreground">{t('system.autoUpdate.safetyNote')}</p>
      </div>
    </div>

    {#if runtimeUnsupported && updates}
      <div class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
        {t('system.autoUpdate.unsupportedRuntime', { runtime: updates.runtime_mode })}
      </div>
    {/if}
    {#if autoUpdatePolicy?.env_locked}
      <div class="text-xs text-muted-foreground">{t('system.autoUpdate.envLocked')}</div>
    {/if}
    {#if autoUpdatePolicy?.track_env_locked}
      <div class="text-xs text-muted-foreground">{t('system.autoUpdate.trackEnvLocked')}</div>
    {/if}
    {#if selectedTrack !== 'stable'}
      <div class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
        {t('system.autoUpdate.trackWarning', { track: selectedTrack })}
      </div>
    {/if}
    {#if autoUpdatePolicy?.last_error}
      <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive font-mono break-all">
        {autoUpdatePolicy.last_error}
      </div>
    {/if}

    <div class="grid grid-cols-1 md:grid-cols-4 gap-3 text-xs">
      <label class="space-y-1.5">
        <span class="block text-[11px] font-medium text-foreground">{t('system.autoUpdate.track')}</span>
        <select
          bind:value={selectedTrack}
          disabled={policyLocked || Boolean(autoUpdatePolicy?.track_env_locked) || savingPolicy}
          class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-xs text-foreground disabled:opacity-60"
        >
          <option value="stable">{t('system.autoUpdate.trackStable')}</option>
          <option value="beta">{t('system.autoUpdate.trackBeta')}</option>
          <option value="alpha">{t('system.autoUpdate.trackAlpha')}</option>
        </select>
      </label>

      <label class="space-y-1.5">
        <span class="block text-[11px] font-medium text-foreground">{t('system.autoUpdate.channel')}</span>
        <select
          bind:value={selectedChannel}
          disabled={policyLocked || savingPolicy}
          class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-xs text-foreground disabled:opacity-60"
        >
          <option value="off">{t('system.autoUpdate.channelOff')}</option>
          <option value="patch">{t('system.autoUpdate.channelPatch')}</option>
          <option value="minor">{t('system.autoUpdate.channelMinor')}</option>
        </select>
      </label>

      <label class="space-y-1.5">
        <span class="block text-[11px] font-medium text-foreground">{t('system.autoUpdate.windowStart')}</span>
        <select
          bind:value={selectedStartHour}
          disabled={policyLocked || savingPolicy || selectedChannel === 'off'}
          class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-xs font-mono text-foreground disabled:opacity-60"
        >
          {#each hours as h}
            <option value={h}>{String(h).padStart(2, '0')}:00</option>
          {/each}
        </select>
      </label>

      <label class="space-y-1.5">
        <span class="block text-[11px] font-medium text-foreground">{t('system.autoUpdate.windowEnd')}</span>
        <select
          bind:value={selectedEndHour}
          disabled={policyLocked || savingPolicy || selectedChannel === 'off'}
          class="w-full h-9 rounded-md border border-input bg-background px-2.5 text-xs font-mono text-foreground disabled:opacity-60"
        >
          {#each hours as h}
            <option value={h}>{String(h).padStart(2, '0')}:00</option>
          {/each}
        </select>
      </label>
    </div>

    {#if policyMessage}
      <div class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300 font-medium">{policyMessage}</div>
    {/if}
    {#if policyError}
      <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive font-medium">{policyError}</div>
    {/if}

    {#if !policyLocked}
      <div class="flex items-center gap-2 pt-1">
        <Button
          size="sm"
          variant="outline"
          disabled={savingPolicy}
          onclick={() => onSaveAutoUpdatePolicy(selectedChannel, selectedTrack, selectedStartHour, selectedEndHour)}
        >
          {savingPolicy ? t('system.autoUpdate.saving') : t('system.autoUpdate.save')}
        </Button>
      </div>
    {/if}
  </div>

  <!-- Anonymous Opt-Out Telemetry & Privacy Card -->
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-start justify-between gap-3 border-b border-border/60 pb-4">
      <div class="space-y-1">
        <div class="flex items-center gap-2">
          <h3 class="text-sm font-semibold text-foreground">{t('system.telemetry.title')}</h3>
          {#if telemetry}
            <Badge
              variant={telemetry.state === 'enabled' ? 'outline' : 'secondary'}
              class="text-[10px] {telemetry.state === 'enabled' ? 'text-emerald-600 dark:text-emerald-400 border-emerald-500/30' : ''}"
            >
              {telemetry.state === 'enabled'
                ? t('system.telemetry.statusEnabled')
                : t('system.telemetry.statusDisabled')}
            </Badge>
          {/if}
        </div>
        <p class="text-xs text-muted-foreground leading-relaxed">{t('system.telemetry.subtitle')}</p>
        <p class="text-[11px] text-muted-foreground">{t('system.telemetry.policyNote')}</p>
      </div>
    </div>

    {#if telemetry?.preview_payload}
      <div class="space-y-1.5">
        <div class="text-[11px] font-medium text-foreground">{t('system.telemetry.previewLabel')}</div>
        <pre class="rounded-lg border border-border bg-muted/40 p-3 text-[11px] font-mono text-muted-foreground overflow-x-auto leading-relaxed">{JSON.stringify(telemetry.preview_payload, null, 2)}</pre>
      </div>
    {/if}

    {#if telemetryMessage}
      <div class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300 font-medium">{telemetryMessage}</div>
    {/if}
    {#if telemetryError}
      <div class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive font-medium">{telemetryError}</div>
    {/if}

    <div class="flex flex-wrap items-center gap-2 pt-1">
      {#if telemetry?.env_locked}
        <span class="text-xs text-muted-foreground">{t('system.telemetry.envLocked')}</span>
      {:else if telemetry}
        {#if !telemetry.enabled}
          <Button size="sm" variant="primary" disabled={telemetryBusy} onclick={() => onSaveTelemetry(true, false)}>
            {t('system.telemetry.enable')}
          </Button>
        {:else}
          <Button size="sm" variant="outline" disabled={telemetryBusy} onclick={() => onSaveTelemetry(false, false)}>
            {t('system.telemetry.disable')}
          </Button>
          <Button size="sm" variant="danger" disabled={telemetryBusy} onclick={() => onSaveTelemetry(false, true)}>
            {t('system.telemetry.disableAndDelete')}
          </Button>
        {/if}
      {/if}
    </div>
  </div>
</div>
