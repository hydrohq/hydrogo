<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';

  interface Props {
    manageLabel?: string | null;
    exportHref?: string | null;
    canImport?: boolean;
    trashLabel?: string | null;
    onManage?: () => void;
    onImport?: () => void;
    onOpenTrash?: () => void;
  }

  let { manageLabel = null, exportHref = null, canImport = false, trashLabel = null, onManage, onImport, onOpenTrash }: Props = $props();

  let open = $state(false);
  let containerEl = $state<HTMLDivElement | null>(null);

  const visible = $derived(Boolean(manageLabel || exportHref || canImport || trashLabel));

  function handleWindowClick(e: MouseEvent) {
    if (!open || !containerEl) return;
    if (!containerEl.contains(e.target as Node)) open = false;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') open = false;
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} />

{#if visible}
  <div class="relative" bind:this={containerEl}>
    <button
      type="button"
      aria-label={t('schema.moreActions')}
      title={t('schema.moreActions')}
      aria-haspopup="menu"
      aria-expanded={open}
      data-testid="list-overflow-menu"
      onclick={() => { open = !open; }}
      class="inline-flex items-center justify-center size-7 rounded-md border border-border/70 sm:border-transparent hover:border-border bg-transparent hover:bg-muted/70 text-muted-foreground hover:text-foreground cursor-pointer transition-colors"
    >
      <svg class="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <circle cx="12" cy="12" r="1"></circle>
        <circle cx="19" cy="12" r="1"></circle>
        <circle cx="5" cy="12" r="1"></circle>
      </svg>
    </button>

    {#if open}
      <div
        role="menu"
        aria-label={t('schema.moreActions')}
        class="absolute right-0 top-full mt-1.5 z-40 min-w-[11.5rem] rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-1 space-y-0.5"
      >
        {#if manageLabel && onManage}
          <button
            type="button"
            role="menuitem"
            onclick={() => {
              open = false;
              onManage();
            }}
            class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors cursor-pointer"
          >{manageLabel}</button>
        {/if}
        {#if exportHref}
          <a
            href={exportHref}
            download
            role="menuitem"
            onclick={() => { open = false; }}
            class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors"
          >{t('schema.exportCsv')}</a>
        {/if}
        {#if canImport && onImport}
          <button
            type="button"
            role="menuitem"
            onclick={() => {
              open = false;
              onImport();
            }}
            class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors cursor-pointer"
          >{t('schema.importCsv')}</button>
        {/if}
        {#if trashLabel && onOpenTrash}
          <button
            type="button"
            role="menuitem"
            onclick={() => {
              open = false;
              onOpenTrash();
            }}
            class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors cursor-pointer"
          >{trashLabel}</button>
        {/if}
      </div>
    {/if}
  </div>
{/if}
