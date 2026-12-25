<script lang="ts">
  import { roleLabel } from '$lib/i18n/labels';
  import { t, i18n, LOCALES, type Locale } from '$lib/i18n/index.svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { sidebar } from '$lib/stores/sidebar.svelte';
  import { theme } from '$lib/stores/theme.svelte';

  interface Props {
    showUserMenu: boolean;
    onToggle: () => void;
    updateAvailable: boolean;
    showSystem: boolean;
    handleNavigate: (path: string) => void;
  }

  let { showUserMenu, onToggle, updateAvailable, showSystem, handleNavigate }: Props = $props();
</script>

<!-- SidebarFooter: Floating Grove-style profile card -->
<div class="border-t border-sidebar-border/70 p-2 relative" data-dropdown="user-menu">
  <button
    type="button"
    onclick={onToggle}
    class="flex w-full items-center gap-2.5 rounded-xl border border-border/75 bg-card p-2 text-left text-sm shadow-2xs hover:border-foreground/20 transition-all cursor-pointer"
  >
    <div class="size-8 rounded-lg bg-gradient-to-br from-indigo-500 to-violet-600 flex items-center justify-center font-semibold text-xs text-white uppercase shadow-2xs shrink-0">
      {auth.user?.email?.[0] || 'A'}
    </div>
    {#if sidebar.open}
      <div class="grid flex-1 text-left text-xs leading-tight min-w-0">
        <span class="truncate font-medium text-foreground">{auth.user?.email || 'admin'}</span>
        <span class="truncate text-muted-foreground capitalize">{roleLabel(auth.user?.role || 'admin')}</span>
      </div>
      <svg class="size-4 text-muted-foreground ml-auto shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <circle cx="12" cy="12" r="1"></circle>
        <circle cx="12" cy="5" r="1"></circle>
        <circle cx="12" cy="19" r="1"></circle>
      </svg>
    {/if}
  </button>

  <!-- User Popover Menu -->
  {#if showUserMenu}
    <div class="absolute bottom-12 left-2 right-2 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg z-50 text-xs">
      <div class="flex items-center gap-2 p-2 border-b border-border/80">
        <div class="size-7 rounded-lg bg-muted flex items-center justify-center font-medium text-xs text-foreground uppercase shrink-0">
          {auth.user?.email?.[0] || 'A'}
        </div>
        <div class="grid flex-1 text-left text-xs leading-tight min-w-0">
          <span class="truncate font-medium text-foreground">{auth.user?.email || 'admin'}</span>
          <span class="truncate text-muted-foreground capitalize">{roleLabel(auth.user?.role || 'admin')}</span>
        </div>
      </div>
      <div class="py-1">
        <a
          href="/admin/account"
          onclick={() => handleNavigate('/account')}
          class="flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors"
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"></path><circle cx="12" cy="7" r="4"></circle></svg>
          <span>{t('nav.account')}</span>
        </a>
        {#if schema.platform}
        <a
          href="/admin/subscription"
          onclick={() => handleNavigate('/subscription')}
          class="flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors"
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect width="20" height="14" x="2" y="5" rx="2"></rect><line x1="2" x2="22" y1="10" y2="10"></line></svg>
          <span>{t('nav.subscription')}</span>
        </a>
        {/if}
        {#if showSystem}
        <a
          href="/admin/system"
          onclick={() => handleNavigate('/system')}
          class="flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors"
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="22 12 18 12 15 21 9 3 6 12 2 12"></polyline></svg>
          <span>{t('nav.telemetry')}</span>
          {#if updateAvailable}
            <span class="ml-auto size-2 shrink-0 rounded-full bg-amber-500"></span>
          {/if}
        </a>
        {/if}
        {#if !theme.forcedLight}
        <button
          type="button"
          onclick={() => theme.toggle()}
          class="w-full flex items-center justify-between px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors cursor-pointer"
        >
          <div class="flex items-center gap-2">
            {#if theme.isDark}
              <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="4"></circle><path d="M12 2v2"></path><path d="M12 20v2"></path><path d="m4.93 4.93 1.41 1.41"></path><path d="m17.66 17.66 1.41 1.41"></path><path d="M2 12h2"></path><path d="M20 12h2"></path><path d="m6.34 17.66-1.41 1.41"></path><path d="m19.07 4.93-1.41 1.41"></path></svg>
            {:else}
              <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"></path></svg>
            {/if}
            <span>{t('nav.theme')}</span>
          </div>
          <span class="text-[11px] text-muted-foreground capitalize">{theme.isDark ? t('nav.dark') : t('nav.light')}</span>
        </button>
        {/if}
        <div class="w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent transition-colors">
          <div class="flex items-center gap-2 shrink-0">
            <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <circle cx="12" cy="12" r="10"></circle>
              <line x1="2" y1="12" x2="22" y2="12"></line>
              <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"></path>
            </svg>
            <span>{t('language.title')}</span>
          </div>
          <select
            aria-label={t('language.title')}
            value={i18n.locale}
            onchange={(e) => i18n.setUserLocale((e.currentTarget as HTMLSelectElement).value as Locale)}
            class="max-w-[110px] rounded border border-border bg-muted/60 px-1.5 py-0.5 text-[11px] font-medium text-foreground cursor-pointer focus:outline-none focus:ring-1 focus:ring-primary"
          >
            {#each LOCALES as loc}
              <option value={loc.code}>{loc.nativeName}</option>
            {/each}
          </select>
        </div>
      </div>
      <div class="border-t border-border/80 pt-1">
        <button
          type="button"
          onclick={() => auth.logout()}
          class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-destructive hover:bg-destructive/10 text-left transition-colors cursor-pointer"
        >
          <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"></path><polyline points="16 17 21 12 16 7"></polyline><line x1="21" y1="12" x2="9" y2="12"></line></svg>
          <span>{t('nav.logout')}</span>
        </button>
      </div>
    </div>
  {/if}
</div>
