<script lang="ts">
  import type { AdminAppWorkspace } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import { BUILTIN_WS_ALL } from '$lib/stores/workspace.svelte';

  interface Props {
    workspaces: AdminAppWorkspace[];
    activeId: string;
    collapsed?: boolean;
    onselect: (workspace: AdminAppWorkspace) => void;
  }

  let { workspaces, activeId, collapsed = false, onselect }: Props = $props();

  let open = $state(false);
  let containerEl = $state<HTMLDivElement | null>(null);
  let triggerEl = $state<HTMLButtonElement | null>(null);

  const active = $derived(workspaces.find((ws) => ws.id === activeId) ?? workspaces[0]);
  const displayName = $derived(active?.label || t('nav.workspace.all'));

  function handleWindowClick(e: MouseEvent) {
    if (!open || !containerEl) return;
    if (!containerEl.contains(e.target as Node)) open = false;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') {
      open = false;
      triggerEl?.focus();
    }
  }

  function pick(ws: AdminAppWorkspace) {
    open = false;
    onselect(ws);
  }

  function swatchGradient(id: string): string {
    if (id === '__operations' || id === 'erp') return 'from-sky-500 via-cyan-500 to-teal-500';
    if (id === '__store' || id === 'store') return 'from-emerald-500 via-teal-500 to-cyan-500';
    if (id === '__content' || id === 'cms') return 'from-amber-500 via-orange-500 to-rose-500';
    return 'from-indigo-500 via-violet-500 to-fuchsia-500';
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} />

{#if workspaces.length > 1}
  <div class="relative min-w-0 flex-1" bind:this={containerEl}>
    <button
      type="button"
      bind:this={triggerEl}
      data-testid="workspace-switcher-trigger"
      aria-haspopup="menu"
      aria-expanded={open}
      aria-label={`${t('nav.workspace.switch')}: ${displayName}`}
      title={displayName}
      onclick={() => { open = !open; }}
      class="flex w-full items-center gap-2 rounded-md px-1.5 py-1.5 text-left transition-colors hover:bg-sidebar-accent hover:text-sidebar-accent-foreground cursor-pointer {collapsed ? 'justify-center px-0' : ''}"
    >
      <span
        class="size-5 shrink-0 rounded-md bg-gradient-to-br {swatchGradient(active?.id || '')} text-[10px] font-semibold text-white inline-flex items-center justify-center shadow-xs"
      >
        {#if active?.id === BUILTIN_WS_ALL}
          <svg class="size-3" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
            <rect x="2" y="2" width="5" height="5" rx="1" />
            <rect x="9" y="2" width="5" height="5" rx="1" />
            <rect x="2" y="9" width="5" height="5" rx="1" />
            <rect x="9" y="9" width="5" height="5" rx="1" />
          </svg>
        {:else}
          {displayName.charAt(0).toUpperCase()}
        {/if}
      </span>
      {#if !collapsed}
        <span class="truncate text-xs font-semibold text-sidebar-foreground flex-1">{displayName}</span>
        <svg class="size-3.5 shrink-0 text-sidebar-foreground/55" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <path d="m7 15 5 5 5-5"></path>
          <path d="m7 9 5-5 5 5"></path>
        </svg>
      {/if}
    </button>

    {#if open}
      <div
        role="menu"
        aria-label={t('nav.workspace.switch')}
        class="absolute left-0 top-full mt-1.5 z-50 w-56 max-w-[calc(100vw-2rem)] rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-1.5 space-y-0.5"
      >
        <div class="px-2 py-1 text-[10px] font-medium uppercase tracking-wider text-muted-foreground">
          {t('nav.workspace.group')}
        </div>
        {#each workspaces as ws (ws.id)}
          {@const selected = ws.id === active?.id}
          <button
            type="button"
            role="menuitemradio"
            aria-checked={selected}
            data-workspace-option={ws.id}
            onclick={() => pick(ws)}
            class="w-full flex items-center gap-2 px-2 py-1.5 rounded-lg text-xs text-left transition-colors cursor-pointer {selected
              ? 'bg-accent font-medium text-foreground'
              : 'text-foreground/85 hover:bg-accent/60'}"
          >
            <span
              class="size-4 shrink-0 rounded bg-gradient-to-br {swatchGradient(ws.id)} text-[9px] font-semibold text-white inline-flex items-center justify-center"
            >
              {#if ws.id === BUILTIN_WS_ALL}
                <svg class="size-2.5" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                  <rect x="2" y="2" width="5" height="5" rx="1" />
                  <rect x="9" y="2" width="5" height="5" rx="1" />
                  <rect x="2" y="9" width="5" height="5" rx="1" />
                  <rect x="9" y="9" width="5" height="5" rx="1" />
                </svg>
              {:else}
                {ws.label.charAt(0).toUpperCase()}
              {/if}
            </span>
            <span class="truncate flex-1">{ws.label}</span>
            {#if selected}
              <svg class="size-3.5 text-primary shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
                <polyline points="20 6 9 17 4 12"></polyline>
              </svg>
            {/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>
{/if}
