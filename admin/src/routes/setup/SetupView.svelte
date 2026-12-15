<script lang="ts">
  import { onMount } from 'svelte';
  import { t, type MessageKey } from '$lib/i18n/index.svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import { auth } from '$lib/stores/auth.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { router } from '$lib/router.svelte';
  import type { ApiResponse } from '$lib/api/types';
  import Button from '$lib/components/ui/Button.svelte';
  import Input from '$lib/components/ui/Input.svelte';
  import BrandLogo from '$lib/components/ui/BrandLogo.svelte';

  interface PresetOption {
    id: string;
    label: string;
    description: string;
  }

  interface SetupStatusPayload {
    required: boolean;
    token_valid: boolean;
    expired: boolean;
    presets?: PresetOption[];
  }

  type ViewPhase = 'loading' | 'ready' | 'completed' | 'expired' | 'invalid';

  let phase = $state<ViewPhase>('loading');
  // Known presets have translated descriptions; others show the server's English text.
  function presetDescription(preset: PresetOption): string {
    const key = `setup.preset.${preset.id}` as MessageKey;
    const message = t(key);
    return message === key ? preset.description : message;
  }

  let presets = $state<PresetOption[]>([]);
  let email = $state('');
  let password = $state('');
  let confirmPassword = $state('');
  let selectedPreset = $state('minimal');
  let showPassword = $state(false);
  let submitting = $state(false);
  let errorMessage = $state<string | null>(null);

  const token = $derived(router.query.get('token')?.trim() ?? '');

  onMount(async () => {
    try {
      const res = await api.get<ApiResponse<SetupStatusPayload>>(
        '/api/v1/admin/setup/status',
        { params: { token }, noAuthRedirect: true },
      );
      const data = res?.data;
      if (!data || !data.required) {
        phase = 'completed';
        return;
      }
      if (Array.isArray(data.presets)) {
        presets = data.presets;
        if (!presets.some((preset) => preset.id === selectedPreset)) {
          selectedPreset = '';
        }
      }
      if (data.expired) {
        phase = 'expired';
      } else if (!data.token_valid) {
        phase = 'invalid';
      } else {
        phase = 'ready';
      }
    } catch (err: unknown) {
      if (err instanceof ApiClientError && err.status === 410) {
        phase = 'completed';
      } else {
        phase = 'invalid';
        errorMessage = err instanceof Error ? err.message : t('setup.failed');
      }
    }
  });

  async function handleSubmit(e: SubmitEvent) {
    e.preventDefault();
    errorMessage = null;

    if (password.length < 12) {
      errorMessage = t('setup.passwordTooShort');
      return;
    }
    if (password !== confirmPassword) {
      errorMessage = t('setup.passwordMismatch');
      return;
    }

    submitting = true;
    try {
      await api.post(
        '/api/v1/admin/setup',
        {
          token,
          email: email.trim(),
          password,
          preset: selectedPreset,
        },
        { noAuthRedirect: true },
      );
      await auth.checkAuth();
      await schema.loadSchema(true);
      router.navigate('/dashboard');
    } catch (err: unknown) {
      if (err instanceof ApiClientError) {
        if (err.status === 410) {
          phase = 'completed';
          return;
        }
        const fieldErr = err.fields ? Object.values(err.fields)[0] : '';
        errorMessage = fieldErr || err.message || t('setup.failed');
      } else {
        errorMessage = t('setup.failed');
      }
    } finally {
      submitting = false;
    }
  }
</script>

<div class="min-h-screen w-full flex flex-col bg-background text-foreground">
  <div class="flex-1 flex flex-col items-center justify-center px-6 py-12">
    <div class="w-full max-w-sm flex flex-col items-center">
      <div class="mb-4">
        <BrandLogo size="lg" showText={false} />
      </div>

      {#if phase === 'loading'}
        <div class="flex flex-col items-center gap-3 py-8 text-xs text-muted-foreground">
          <div class="size-5 animate-spin rounded-full border-2 border-primary border-t-transparent"></div>
          <span>{t('setup.checking')}</span>
        </div>
      {:else if phase === 'completed'}
        <h1 class="text-lg font-medium tracking-tight text-foreground text-center">
          {t('setup.completedTitle')}
        </h1>
        <p class="mt-2 text-xs text-muted-foreground text-center">
          {t('setup.completedHelp')}
        </p>
        <Button
          variant="primary"
          size="md"
          class="w-full mt-6 font-medium"
          onclick={() => router.navigate('/login')}
        >
          {t('setup.goToLogin')}
        </Button>
      {:else if phase === 'expired' || phase === 'invalid'}
        <h1 class="text-lg font-medium tracking-tight text-foreground text-center">
          {phase === 'expired' ? t('setup.expiredTitle') : t('setup.invalidTitle')}
        </h1>
        <p class="mt-2 text-xs text-muted-foreground text-center leading-relaxed">
          {phase === 'expired' ? t('setup.expiredHelp') : t('setup.invalidHelp')}
        </p>
        {#if errorMessage}
          <div class="w-full mt-4 px-3.5 py-2.5 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs text-center">
            {errorMessage}
          </div>
        {/if}
        <Button
          variant="outline"
          size="md"
          class="w-full mt-6 font-medium"
          onclick={() => router.navigate('/login')}
        >
          {t('setup.goToLogin')}
        </Button>
      {:else}
        <h1 class="text-lg font-medium tracking-tight text-foreground text-center">
          {t('setup.title')}
        </h1>
        <p class="mt-1.5 mb-7 text-xs text-muted-foreground text-center">
          {t('setup.subtitle')}
        </p>

        <form onsubmit={handleSubmit} class="w-full flex flex-col gap-4">
          {#if errorMessage}
            <div
              role="alert"
              class="px-3.5 py-2.5 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs flex items-start gap-2"
            >
              <svg class="size-4 shrink-0 mt-0.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
                <circle cx="12" cy="12" r="10"></circle>
                <line x1="12" y1="8" x2="12" y2="12"></line>
                <line x1="12" y1="16" x2="12.01" y2="16"></line>
              </svg>
              <span>{errorMessage}</span>
            </div>
          {/if}

          <Input
            label={t('setup.email')}
            type="email"
            placeholder="admin@example.com"
            bind:value={email}
            required
            autofocus
          />

          <div class="relative">
            <Input
              label={t('setup.password')}
              type={showPassword ? 'text' : 'password'}
              placeholder={t('account.pwdMin')}
              bind:value={password}
              required
            />
            <button
              type="button"
              onclick={() => (showPassword = !showPassword)}
              aria-label={showPassword ? t('login.hidePassword') : t('login.showPassword')}
              class="absolute right-2.5 bottom-2 p-1 text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
            >
              {#if showPassword}
                <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                  <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                  <line x1="1" y1="1" x2="23" y2="23" />
                </svg>
              {:else}
                <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                  <circle cx="12" cy="12" r="3" />
                </svg>
              {/if}
            </button>
          </div>

          <Input
            label={t('setup.confirmPassword')}
            type={showPassword ? 'text' : 'password'}
            placeholder={t('account.pwdRepeat')}
            bind:value={confirmPassword}
            required
          />

          <div class="space-y-1.5">
            <label for="setup-preset" class="block text-xs font-medium text-foreground">
              {t('setup.presetLabel')}
            </label>
            <select
              id="setup-preset"
              bind:value={selectedPreset}
              class="w-full rounded-md border border-input bg-background px-3 py-2 text-xs text-foreground shadow-xs focus:outline-none focus:ring-1 focus:ring-ring"
            >
              <option value="">{t('setup.presetNone')}</option>
              {#if presets.length > 0}
                {#each presets as preset (preset.id)}
                  <option value={preset.id}>{preset.label} — {presetDescription(preset)}</option>
                {/each}
              {:else}
                <option value="minimal">Minimal</option>
                <option value="blog">Blog</option>
                <option value="commerce">Commerce</option>
                <option value="crm">CRM</option>
              {/if}
            </select>
          </div>

          <Button
            type="submit"
            variant="primary"
            size="md"
            class="w-full mt-2 font-medium gap-2"
            loading={submitting}
          >
            <span>{submitting ? t('setup.submitting') : t('setup.submit')}</span>
            <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M5 12h14" />
              <path d="m12 5 7 7-7 7" />
            </svg>
          </Button>
        </form>
      {/if}
    </div>
  </div>
</div>
