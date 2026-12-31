<script lang="ts">
  import { roleLabel } from '$lib/i18n/labels';
  import { t, i18n, LOCALES, getLocaleInfo, type Locale } from '$lib/i18n/index.svelte';
  import { onMount } from 'svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import { api, formatApiClientError } from '$lib/api/client';
  import { confirmAction } from '$lib/confirm';
  import type { ApiResponse } from '$lib/api/types';
  import Button from '$lib/components/ui/Button.svelte';
  import Input from '$lib/components/ui/Input.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
  import ActiveDevicesPanel from './ActiveDevicesPanel.svelte';

  interface SessionItem {
    id: string;
    ip_address?: string;
    user_agent?: string;
    current?: boolean;
    created_at?: string;
    last_active_at?: string;
  }

  function normalizeSession(raw: Record<string, any>): SessionItem {
    return {
      id: String(raw.id ?? raw.ID ?? ''),
      ip_address: raw.ip_address ?? raw.IPAddress ?? '',
      user_agent: raw.user_agent ?? raw.UserAgent ?? '',
      current: Boolean(raw.current ?? raw.Current),
      created_at: raw.created_at ?? raw.CreatedAt,
      last_active_at: raw.last_active_at ?? raw.last_seen_at ?? raw.LastSeenAt,
    };
  }

  interface PersonalToken {
    id: string;
    name: string;
    prefix: string;
    created_at: string;
    expires_at?: string;
    last_used_at?: string;
  }

  type ActiveTab = 'profile' | 'security' | 'mfa' | 'sessions' | 'tokens' | 'export';
  let languageSaved = $state(false);
  let activeTab = $state<ActiveTab>('profile');

  // Password change state
  let currentPassword = $state('');
  let newPassword = $state('');
  let confirmPassword = $state('');
  let passwordLoading = $state(false);
  let passwordSuccess = $state<string | null>(null);
  let passwordError = $state<string | null>(null);

  // MFA state
  let mfaEnrolling = $state(false);
  let mfaSecret = $state<string | null>(null);
  let mfaQrData = $state<string | null>(null);
  let mfaRecoveryCodes = $state<string[]>([]);
  let mfaCode = $state('');
  let mfaDisablePassword = $state('');
  let mfaDisableCode = $state('');
  let mfaLoading = $state(false);
  let mfaError = $state<string | null>(null);
  let mfaSuccess = $state<string | null>(null);

  // Sessions state
  let sessions = $state<SessionItem[]>([]);
  let loadingSessions = $state(false);
  let revokingSessions = $state(false);
  let revokeSuccess = $state<string | null>(null);

  // Tokens state
  let tokens = $state<PersonalToken[]>([]);
  let loadingTokens = $state(false);
  let tokenModalOpen = $state(false);
  let newTokenName = $state('');
  let newTokenDays = $state(30);
  let creatingToken = $state(false);
  let tokenError = $state<string | null>(null);
  let issuedTokenValue = $state<string | null>(null);
  let copiedToken = $state(false);

  // Token revoke confirm
  let deleteTokenTarget = $state<PersonalToken | null>(null);
  let revokingToken = $state(false);

  // Data export state
  let exporting = $state(false);

  async function handlePasswordChange(e: SubmitEvent) {
    e.preventDefault();
    passwordError = null;
    passwordSuccess = null;

    if (newPassword !== confirmPassword) {
      passwordError = t('account.passwordMismatch');
      return;
    }
    if (newPassword.length < 8) {
      passwordError = t('account.passwordTooShort');
      return;
    }

    passwordLoading = true;
    try {
      await api.post('/auth/me/credentials', {
        current_password: currentPassword,
        new_password: newPassword,
        confirm_password: confirmPassword,
        invalidate_other_sessions: true,
      });
      passwordSuccess = t('account.passwordUpdated');
      currentPassword = '';
      newPassword = '';
      confirmPassword = '';
    } catch (err: any) {
      passwordError = err.message || t('account.passwordFailed');
    } finally {
      passwordLoading = false;
    }
  }

  async function handleStartMFAEnroll() {
    mfaLoading = true;
    mfaError = null;
    mfaSuccess = null;
    try {
      const res = await api.post<any>('/api/v1/admin/account/mfa/enroll', {});
      const payload = res?.data ?? res;
      if (payload && (payload.secret || payload.Secret)) {
        mfaSecret = payload.secret || payload.Secret;
        mfaQrData = payload.qr_svg || payload.url || payload.otpauth_url || payload.provisioning || payload.Provisioning || null;
        mfaRecoveryCodes = Array.isArray(payload.recovery_codes)
          ? payload.recovery_codes
          : Array.isArray(payload.RecoveryCodes)
            ? payload.RecoveryCodes
            : [];
        mfaEnrolling = true;
      }
    } catch (err: any) {
      mfaError = err.message || t('account.mfaEnrollFailed');
    } finally {
      mfaLoading = false;
    }
  }

  async function handleConfirmMFAEnable(e: SubmitEvent) {
    e.preventDefault();
    if (!mfaCode.trim()) return;
    mfaLoading = true;
    mfaError = null;
    try {
      await api.post('/api/v1/admin/account/mfa/enable', {
        code: mfaCode.trim(),
      });
      mfaSuccess = t('account.mfaEnabled');
      mfaEnrolling = false;
      mfaSecret = null;
      mfaRecoveryCodes = [];
      mfaCode = '';
      await auth.checkAuth();
    } catch (err: any) {
      mfaError = err.message || t('account.mfaInvalidCode');
    } finally {
      mfaLoading = false;
    }
  }

  async function handleDisableMFA(e: SubmitEvent) {
    e.preventDefault();
    if (!mfaDisableCode) return;
    mfaLoading = true;
    mfaError = null;
    mfaSuccess = null;
    try {
      await api.post('/api/v1/admin/account/mfa/disable', {
        password: mfaDisablePassword,
        code: mfaDisableCode,
      });
      mfaSuccess = t('account.mfaDisabled');
      mfaDisablePassword = '';
      mfaDisableCode = '';
      await auth.checkAuth();
    } catch (err: any) {
      mfaError = err.message || t('account.mfaDisableFailed');
    } finally {
      mfaLoading = false;
    }
  }

  async function loadSessions() {
    loadingSessions = true;
    try {
      const res = await api.get<any>('/auth/me/sessions');
      const rawList = Array.isArray(res?.data)
        ? res.data
        : Array.isArray(res?.sessions)
          ? res.sessions
          : [];
      sessions = rawList.map(normalizeSession);
    } catch (e) {
      tokenError = formatApiClientError(e, t('api.error.requestFailed'));
      sessions = [];
    } finally {
      loadingSessions = false;
    }
  }

  async function handleRevokeOtherSessions() {
    const ok = await confirmAction({
      title: t('account.confirm.revokeOtherSessionsTitle'),
      description: t('account.confirm.revokeOtherSessionsDesc'),
      confirmLabel: t('account.signOutOthers'),
      cancelLabel: t('common.cancel'),
      variant: 'destructive',
    });
    if (!ok) return;
    revokingSessions = true;
    revokeSuccess = null;
    try {
      await api.post('/auth/me/sessions/revoke-others', {});
      revokeSuccess = t('account.sessionsRevoked');
      await loadSessions();
    } catch (e: any) {
      tokenError = formatApiClientError(e, t('api.error.requestFailed'));
    } finally {
      revokingSessions = false;
    }
  }

  async function loadTokens() {
    loadingTokens = true;
    try {
      const res = await api.get<ApiResponse<PersonalToken[]>>('/api/v1/admin/account/tokens');
      if (res?.data && Array.isArray(res.data)) {
        tokens = res.data;
      } else {
        tokens = [];
      }
    } catch (e) {
      tokenError = formatApiClientError(e, t('api.error.requestFailed'));
      tokens = [];
    } finally {
      loadingTokens = false;
    }
  }

  async function handleCreateToken(e: SubmitEvent) {
    e.preventDefault();
    if (!newTokenName.trim()) return;
    creatingToken = true;
    tokenError = null;
    try {
      const res = await api.post<ApiResponse<{ token: string; key?: string }>>('/api/v1/admin/account/tokens', {
        name: newTokenName.trim(),
        expires_in_days: Number(newTokenDays) || 30,
      });
      issuedTokenValue = res?.data?.token || res?.data?.key || null;
      await loadTokens();
    } catch (err: any) {
      tokenError = formatApiClientError(err, t('account.tokenIssueFailed'));
    } finally {
      creatingToken = false;
    }
  }

  async function handleRevokeToken() {
    if (!deleteTokenTarget) return;
    revokingToken = true;
    try {
      await api.delete(`/api/v1/admin/account/tokens/${deleteTokenTarget.id}`);
      deleteTokenTarget = null;
      await loadTokens();
    } catch (e) {
      tokenError = formatApiClientError(e, t('api.error.requestFailed'));
    } finally {
      revokingToken = false;
    }
  }

  async function handleExportUserData() {
    exporting = true;
    try {
      const res = await api.get<any>('/auth/me/export');
      const blob = new Blob([JSON.stringify(res, null, 2)], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `user-export-${auth.user?.id || 'me'}.json`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      tokenError = formatApiClientError(e, t('api.error.requestFailed'));
    } finally {
      exporting = false;
    }
  }

  onMount(() => {
    loadSessions();
    loadTokens();
  });
</script>

<div class="flex flex-1 flex-col">
  <div class="@container/main flex flex-1 flex-col gap-4 w-full">
    <!-- Header -->
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-border pb-4">
      <div>
        <h2 class="text-xl font-semibold tracking-tight text-foreground">{t('account.title')}</h2>
        <p class="text-xs text-muted-foreground mt-0.5">{t('account.subtitle')}</p>
      </div>

      <div class="flex items-center gap-2">
        <Badge variant="outline" class="font-mono text-xs uppercase">
          {t('account.roleBadge', { role: roleLabel(auth.user?.role || 'admin') })}
        </Badge>
        <span class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs font-medium bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border border-emerald-500/20">
          <span class="size-1.5 rounded-full bg-emerald-500"></span> {t('account.activeStaff')}
        </span>
      </div>
    </div>

    <!-- Navigation Tabs -->
    <div class="flex items-center gap-1 border-b border-border overflow-x-auto pb-px">
      <button
        type="button"
        onclick={() => (activeTab = 'profile')}
        class="shrink-0 whitespace-nowrap px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'profile' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('account.tab.profile')}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'security')}
        class="shrink-0 whitespace-nowrap px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'security' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('account.tab.password')}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'mfa')}
        class="shrink-0 whitespace-nowrap px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'mfa' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('account.tab.mfa')}
      </button>
      <button
        type="button"
        onclick={() => { activeTab = 'sessions'; loadSessions(); }}
        class="shrink-0 whitespace-nowrap px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'sessions' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('account.tab.sessions', { count: sessions.length })}
      </button>
      <button
        type="button"
        onclick={() => { activeTab = 'tokens'; loadTokens(); }}
        class="shrink-0 whitespace-nowrap px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'tokens' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('account.tab.tokens', { count: tokens.length })}
      </button>
      <button
        type="button"
        onclick={() => (activeTab = 'export')}
        class="shrink-0 whitespace-nowrap px-3.5 py-2 text-xs font-medium border-b-2 transition-colors cursor-pointer {activeTab === 'export' ? 'border-primary text-foreground font-semibold' : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {t('account.tab.export')}
      </button>
    </div>

    <!-- Tab 1: Profile -->
    {#if activeTab === 'profile'}
      <div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-6">
        <div class="flex items-center gap-4">
          <div class="size-16 rounded-full bg-primary/10 border border-primary/20 flex items-center justify-center text-primary font-bold text-2xl uppercase">
            {auth.user?.email?.[0] || 'U'}
          </div>
          <div>
            <h3 class="text-base font-semibold text-foreground">{auth.user?.email}</h3>
            <p class="text-xs text-muted-foreground">ID: <code class="font-mono">{auth.user?.id || 'default'}</code></p>
          </div>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-2 gap-4 pt-4 border-t border-border/60">
          <div>
            <span class="block text-xs font-medium text-muted-foreground mb-1">{t('account.email')}</span>
            <div class="p-2.5 rounded-lg border border-border bg-muted/30 text-xs font-mono text-foreground">
              {auth.user?.email}
            </div>
          </div>

          <div>
            <span class="block text-xs font-medium text-muted-foreground mb-1">{t('account.role')}</span>
            <div class="p-2.5 rounded-lg border border-border bg-muted/30 text-xs text-foreground capitalize">
              {roleLabel(auth.user?.role || 'admin')}
            </div>
          </div>
        </div>
      </div>

      <div class="rounded-xl border border-border bg-card p-6 shadow-xs mt-4 space-y-3">
        <div>
          <h3 class="text-sm font-semibold text-foreground">{t('language.title')}</h3>
          <p class="text-xs text-muted-foreground mt-0.5">{t('language.description')}</p>
        </div>
        <label class="block text-xs font-medium text-foreground" for="admin-language">{t('language.mine')}</label>
        <select
          id="admin-language"
          class="h-9 w-full max-w-xs rounded-md border border-input bg-background px-3 text-sm text-foreground"
          value={i18n.userChoice ?? ''}
          onchange={async (e) => {
            const value = (e.currentTarget as HTMLSelectElement).value;
            await i18n.setUserLocale(value === '' ? null : (value as Locale));
            languageSaved = true;
            setTimeout(() => (languageSaved = false), 2500);
          }}
        >
          <option value="">{t('language.useDefault', { language: getLocaleInfo(i18n.projectDefault ?? 'en').nativeName })}</option>
          {#each LOCALES as loc}
            <option value={loc.code}>{loc.nativeName}</option>
          {/each}
        </select>
        {#if languageSaved}
          <p class="text-xs text-emerald-600" role="status">{t('language.saved')}</p>
        {/if}
      </div>

    <!-- Tab 2: Security & Password -->
    {:else if activeTab === 'security'}
      <div class="rounded-2xl border border-border/80 bg-card p-6 hydro-card max-w-2xl space-y-4">
        <div>
          <h3 class="text-sm font-semibold text-foreground">{t('account.changePassword')}</h3>
          <p class="text-xs text-muted-foreground mt-0.5">{t('account.changePasswordHelp')}</p>
        </div>

        {#if passwordSuccess}
          <div class="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-600 dark:text-emerald-400 text-xs">
            {passwordSuccess}
          </div>
        {/if}

        {#if passwordError}
          <div class="p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs">
            {passwordError}
          </div>
        {/if}

        <form onsubmit={handlePasswordChange} class="space-y-4 pt-2">
          <div>
            <label for="current-pwd" class="block text-xs font-medium text-foreground mb-1">{t('account.currentPassword')}</label>
            <Input id="current-pwd" type="password" bind:value={currentPassword} required placeholder="••••••••••••" />
          </div>

          <div>
            <label for="new-pwd" class="block text-xs font-medium text-foreground mb-1">{t('account.newPassword')}</label>
            <Input id="new-pwd" type="password" bind:value={newPassword} required minlength={8} placeholder={t('account.pwdMin')} />
          </div>

          <div>
            <label for="confirm-pwd" class="block text-xs font-medium text-foreground mb-1">{t('account.confirmPassword')}</label>
            <Input id="confirm-pwd" type="password" bind:value={confirmPassword} required minlength={8} placeholder={t('account.pwdRepeat')} />
          </div>

          <div class="pt-2">
            <Button type="submit" disabled={passwordLoading}>
              {passwordLoading ? t('account.updatingPassword') : t('account.savePassword')}
            </Button>
          </div>
        </form>
      </div>

    <!-- Tab 3: MFA / 2FA -->
    {:else if activeTab === 'mfa'}
      <div class="rounded-2xl border border-border/80 bg-card p-6 hydro-card max-w-2xl space-y-5">
        <div>
          <h3 class="text-sm font-semibold text-foreground">{t('account.totpTitle')}</h3>
          <p class="text-xs text-muted-foreground mt-0.5">{t('account.totpHelp')}</p>
        </div>

        {#if mfaSuccess}
          <div class="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-600 dark:text-emerald-400 text-xs">
            {mfaSuccess}
          </div>
        {/if}

        {#if mfaError}
          <div class="p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs">
            {mfaError}
          </div>
        {/if}

        {#if !mfaEnrolling}
          <div class="flex items-center justify-between p-4 rounded-lg border border-border bg-muted/20">
            <div>
              <p class="text-xs font-medium text-foreground">{t('account.mfaApp')}</p>
              <p class="text-[11px] text-muted-foreground mt-0.5">{t('account.mfaAppHelp')}</p>
            </div>
            <Button variant="outline" onclick={handleStartMFAEnroll} disabled={mfaLoading}>
              {mfaLoading ? t('common.loading') : t('account.setupAuthenticator')}
            </Button>
          </div>

          <!-- Disable Form -->
          <div class="pt-4 border-t border-border">
            <h4 class="text-xs font-semibold text-muted-foreground uppercase tracking-wider mb-3">{t('account.disable2fa')}</h4>
            <form onsubmit={handleDisableMFA} class="space-y-3">
              <div>
                <label for="mfa-disable-pwd" class="block text-xs font-medium text-foreground mb-1">{t('account.confirmPwdLabel')}</label>
                <Input id="mfa-disable-pwd" type="password" bind:value={mfaDisablePassword} placeholder={t('account.currentPwdPlaceholder')} required />
              </div>
              <div>
                <label for="mfa-disable-code" class="block text-xs font-medium text-foreground mb-1">{t('account.currentCode')}</label>
                <Input id="mfa-disable-code" type="text" bind:value={mfaDisableCode} placeholder="123456" maxlength={6} required />
              </div>
              <Button type="submit" variant="danger" disabled={mfaLoading}>
                {t('account.disable2fa')}
              </Button>
            </form>
          </div>
        {:else}
          <!-- Enrollment Flow -->
          <div class="p-4 rounded-xl border border-primary/30 bg-primary/5 space-y-4">
            <h4 class="text-xs font-semibold text-foreground">{t('account.mfaStep1')}</h4>
            {#if mfaQrData}
              <div class="p-3 bg-white rounded-lg inline-block shadow-xs">
                {#if mfaQrData.startsWith('<svg')}
                  <!-- Rendered as an isolated image data URI so SVG cannot execute scripts -->
                  <img
                    src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(mfaQrData)}`}
                    alt="MFA QR code"
                    class="size-40"
                  />
                {:else}
                  <p class="text-xs text-black font-mono break-all">{mfaQrData}</p>
                {/if}
              </div>
            {/if}
            {#if mfaSecret}
              <div>
                <span class="block text-[11px] font-medium text-muted-foreground mb-1">{t('account.mfaSecret')}</span>
                <code class="px-2.5 py-1 rounded bg-muted border border-border font-mono text-xs select-all text-foreground">{mfaSecret}</code>
              </div>
            {/if}
            {#if mfaRecoveryCodes.length > 0}
              <div>
                <span class="block text-[11px] font-medium text-muted-foreground mb-1">{t('account.mfaRecoveryCodes')}</span>
                <div class="grid grid-cols-2 gap-1.5 p-2.5 rounded bg-muted border border-border font-mono text-xs select-all text-foreground">
                  {#each mfaRecoveryCodes as rc}
                    <span>{rc}</span>
                  {/each}
                </div>
              </div>
            {/if}

            <h4 class="text-xs font-semibold text-foreground pt-2">{t('account.mfaStep2')}</h4>
            <form onsubmit={handleConfirmMFAEnable} class="space-y-3">
              <Input type="text" bind:value={mfaCode} placeholder="000000" maxlength={6} class="font-mono tracking-widest text-base text-center w-40" required />
              <div class="flex items-center gap-2">
                <Button type="submit" disabled={mfaLoading}>{t('account.mfaVerify')}</Button>
                <Button type="button" variant="outline" onclick={() => { mfaEnrolling = false; }}>{t('account.cancel')}</Button>
              </div>
            </form>
          </div>
        {/if}
      </div>

    <!-- Tab 4: Active Sessions -->
    {:else if activeTab === 'sessions'}
      <div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-4">
        <div class="flex items-center justify-between">
          <div>
            <h3 class="text-sm font-semibold text-foreground">{t('account.sessions')}</h3>
            <p class="text-xs text-muted-foreground mt-0.5">{t('account.sessionsHelp')}</p>
          </div>
          <Button variant="outline" onclick={handleRevokeOtherSessions} disabled={revokingSessions || sessions.length <= 1}>
            {revokingSessions ? t('account.revokingSessions') : t('account.signOutOthers')}
          </Button>
        </div>

        {#if revokeSuccess}
          <div class="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-600 dark:text-emerald-400 text-xs">
            {revokeSuccess}
          </div>
        {/if}

        <div class="divide-y divide-border border border-border rounded-lg overflow-hidden">
          {#if loadingSessions}
            <div class="p-6 text-center text-xs text-muted-foreground">{t('account.loadingSessions')}</div>
          {:else if sessions.length === 0}
            <div class="p-6 text-center text-xs text-muted-foreground">{t('account.noSessions')}</div>
          {:else}
            {#each sessions as s}
              <div class="p-4 flex items-center justify-between gap-4 bg-card hover:bg-muted/30 transition-colors">
                <div class="flex items-center gap-3">
                  <div class="size-8 rounded-lg bg-muted flex items-center justify-center text-muted-foreground">
                    <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="2" y="3" width="20" height="14" rx="2" ry="2"></rect><line x1="8" y1="21" x2="16" y2="21"></line><line x1="12" y1="17" x2="12" y2="21"></line></svg>
                  </div>
                  <div class="grid text-left leading-tight min-w-0">
                    <div class="flex items-center gap-2">
                      <span class="text-xs font-semibold text-foreground truncate">{s.user_agent || t('account.browserSession')}</span>
                      {#if s.current}
                        <Badge variant="outline" class="text-[10px] bg-primary/10 text-primary border-primary/20">{t('account.thisDevice')}</Badge>
                      {/if}
                    </div>
                    <span class="text-[11px] text-muted-foreground font-mono mt-0.5">{s.ip_address || '127.0.0.1'} • {t('account.lastActive', { time: s.last_active_at ? new Date(s.last_active_at).toLocaleString(i18n.locale) : t('account.justNow') })}</span>
                  </div>
                </div>
              </div>
            {/each}
          {/if}
        </div>
      </div>

      <ActiveDevicesPanel />

    <!-- Tab 5: Personal Tokens -->
    {:else if activeTab === 'tokens'}
      <div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-4">
        <div class="flex items-center justify-between">
          <div>
            <h3 class="text-sm font-semibold text-foreground">{t('account.tokens')}</h3>
            <p class="text-xs text-muted-foreground mt-0.5">{t('account.tokensHelp')}</p>
          </div>
          <Button onclick={() => { tokenModalOpen = true; newTokenName = ''; issuedTokenValue = null; }}>
            {t('account.newToken')}
          </Button>
        </div>

        <div class="divide-y divide-border border border-border rounded-lg overflow-hidden">
          {#if loadingTokens}
            <div class="p-6 text-center text-xs text-muted-foreground">{t('account.loadingTokens')}</div>
          {:else if tokens.length === 0}
            <div class="p-6 text-center text-xs text-muted-foreground">{t('account.noTokens')}</div>
          {:else}
            {#each tokens as tok}
              <div class="p-4 flex items-center justify-between gap-4 bg-card hover:bg-muted/30 transition-colors">
                <div class="grid text-left leading-tight min-w-0">
                  <div class="flex items-center gap-2">
                    <span class="text-xs font-semibold text-foreground">{tok.name}</span>
                    <code class="text-[10px] px-1.5 py-0.5 rounded bg-muted border border-border font-mono">{tok.prefix}...</code>
                  </div>
                  <span class="text-[11px] text-muted-foreground mt-0.5">{t('account.tokenCreated', { date: new Date(tok.created_at).toLocaleDateString(i18n.locale) })} {tok.expires_at ? `• ${t('account.tokenExpires', { date: new Date(tok.expires_at).toLocaleDateString(i18n.locale) })}` : ''}</span>
                </div>
                <Button variant="danger" onclick={() => (deleteTokenTarget = tok)}>{t('account.revoke')}</Button>
              </div>
            {/each}
          {/if}
        </div>
      </div>

    <!-- Tab 6: Data Export -->
    {:else if activeTab === 'export'}
      <div class="rounded-2xl border border-border/80 bg-card p-6 hydro-card max-w-2xl space-y-4">
        <div>
          <h3 class="text-sm font-semibold text-foreground">{t('account.gdprTitle')}</h3>
          <p class="text-xs text-muted-foreground mt-0.5">{t('account.gdprHelp')}</p>
        </div>

        <div class="pt-2">
          <Button onclick={handleExportUserData} disabled={exporting}>
            {exporting ? t('account.generatingExport') : t('account.downloadExport')}
          </Button>
        </div>
      </div>
    {/if}
  </div>
</div>

<!-- Modal: New Token -->
<Modal bind:open={tokenModalOpen} title={t('account.tokenModalTitle')} onclose={() => (tokenModalOpen = false)}>
  {#if issuedTokenValue}
    <div class="space-y-4">
      <div class="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-600 dark:text-emerald-400 text-xs">
        {t('account.tokenCopyNow')}
      </div>
      <div class="flex items-center gap-2">
        <Input type="text" readonly value={issuedTokenValue} class="font-mono text-xs select-all" />
        <Button
          variant="outline"
          onclick={() => {
            navigator.clipboard.writeText(issuedTokenValue || '');
            copiedToken = true;
            setTimeout(() => (copiedToken = false), 2000);
          }}
        >
          {copiedToken ? t('common.copied') : t('common.copy')}
        </Button>
      </div>
      <div class="flex justify-end pt-2">
        <Button onclick={() => (tokenModalOpen = false)}>{t('account.done')}</Button>
      </div>
    </div>
  {:else}
    <form onsubmit={handleCreateToken} class="space-y-4">
      {#if tokenError}
        <div class="p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs">
          {tokenError}
        </div>
      {/if}
      <div>
        <label for="tok-name" class="block text-xs font-medium text-foreground mb-1">{t('account.tokenName')}</label>
        <Input id="tok-name" type="text" bind:value={newTokenName} placeholder={t('account.tokenNamePlaceholder')} required />
      </div>
      <div>
        <label for="tok-days" class="block text-xs font-medium text-foreground mb-1">{t('account.tokenExpiry')}</label>
        <Input id="tok-days" type="number" bind:value={newTokenDays} min={1} max={365} required />
      </div>
      <div class="flex justify-end gap-2 pt-2">
        <Button type="button" variant="outline" onclick={() => (tokenModalOpen = false)}>{t('account.cancel')}</Button>
        <Button type="submit" disabled={creatingToken}>{t('account.tokenGenerate')}</Button>
      </div>
    </form>
  {/if}
</Modal>

<!-- Modal: Revoke Token Confirm -->
<ConfirmDialog
  open={!!deleteTokenTarget}
  title={t('account.revokeTitle')}
  description={t('account.revokeDescription', { name: deleteTokenTarget?.name ?? '' })}
  confirmLabel={t('account.revokeConfirm')}
  loading={revokingToken}
  onconfirm={handleRevokeToken}
  oncancel={() => (deleteTokenTarget = null)}
/>
