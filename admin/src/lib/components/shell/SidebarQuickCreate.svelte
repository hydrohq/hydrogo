<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { collectionLabel } from '$lib/i18n/labels';
  import { schema } from '$lib/stores/schema.svelte';
  import { sidebar } from '$lib/stores/sidebar.svelte';
  import { isQuickCreateCollection } from './sidebarGroups';

  interface Props {
    open: boolean;
    canWriteAny: boolean;
    canWriteMedia: boolean;
    canWriteCommerce: boolean;
    isAdmin: boolean;
    moduleOn: (name: string) => boolean;
    onToggle: () => void;
    onNavigate: (path: string) => void;
  }

  let {
    open,
    canWriteAny,
    canWriteMedia,
    canWriteCommerce,
    isAdmin,
    moduleOn,
    onToggle,
    onNavigate,
  }: Props = $props();
</script>

<div class="flex items-center gap-1.5 pt-1 pb-1 relative" data-dropdown="quick-create">
  {#if canWriteAny || canWriteMedia}
    <button
      type="button"
      onclick={onToggle}
      class="flex flex-1 items-center justify-center gap-2 h-8 rounded-md border border-sidebar-border bg-background/70 text-sidebar-foreground text-xs font-medium hover:bg-sidebar-accent hover:text-sidebar-accent-foreground transition-colors cursor-pointer px-2.5 {sidebar.open ? '' : 'justify-center !px-0'}"
      title={t('nav.quickCreate')}
    >
      <svg class="size-3.5 shrink-0 text-sidebar-foreground/75" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <circle cx="12" cy="12" r="10"></circle>
        <line x1="12" y1="8" x2="12" y2="16"></line>
        <line x1="8" y1="12" x2="16" y2="12"></line>
      </svg>
      {#if sidebar.open}
        <span class="truncate">{t('nav.quickCreate')}</span>
      {/if}
    </button>
  {/if}

  {#if sidebar.open && isAdmin}
    <button
      type="button"
      onclick={() => onNavigate('/audit')}
      class="size-8 shrink-0 flex items-center justify-center rounded-md border border-sidebar-border bg-background/70 hover:bg-sidebar-accent text-sidebar-foreground/80 hover:text-sidebar-foreground transition-colors cursor-pointer"
      title={t('nav.auditLog')}
    >
      <svg class="size-3.5 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <rect width="20" height="16" x="2" y="4" rx="2"></rect>
        <path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"></path>
      </svg>
      <span class="sr-only">{t('nav.audit')}</span>
    </button>
  {/if}

  {#if open}
    <div class="absolute left-0 top-10 w-52 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg z-50 text-xs animate-modal-in">
      <div class="px-2.5 py-1.5 text-[11px] font-medium text-muted-foreground">
        {t('nav.createNew')}
      </div>
      {#if moduleOn('pages')}
        <button
          type="button"
          class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors cursor-pointer"
          onclick={() => onNavigate('/pages/new')}
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z"></path><polyline points="14 2 14 8 20 8"></polyline></svg>
          <span>{t('nav.newPage')}</span>
        </button>
      {/if}
      {#if moduleOn('news')}
        <button
          type="button"
          class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors cursor-pointer"
          onclick={() => onNavigate('/news/new')}
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M4 22h16a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2H8a2 2 0 0 0-2 2v16a2 2 0 0 1-2 2Zm0 0a2 2 0 0 1-2-2v-9c0-1.1.9-2 2-2h2"></path></svg>
          <span>{t('nav.newArticle')}</span>
        </button>
      {/if}
      {#if moduleOn('media') && canWriteMedia}
        <button
          type="button"
          class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors cursor-pointer"
          onclick={() => onNavigate('/media')}
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect width="18" height="18" x="3" y="3" rx="2" ry="2"></rect><circle cx="9" cy="9" r="2"></circle><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"></path></svg>
          <span>{t('nav.uploadMedia')}</span>
        </button>
      {/if}
      {#if moduleOn('commerce') && canWriteCommerce && ((schema.schema?.resources?.length ?? 0) === 0 || schema.getCollection('products'))}
        <button
          type="button"
          class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors cursor-pointer"
          onclick={() => onNavigate('/commerce/products/new')}
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M12 2H2v10l9.29 9.29c.94.94 2.48.94 3.42 0l6.58-6.58c.94-.94.94-2.48 0-3.42L12 2Z"></path><path d="M7 7h.01"></path></svg>
          <span>{t('products.new')}</span>
        </button>
      {/if}
      {#each schema.collections.filter(isQuickCreateCollection) as col (col.id)}
        <button
          type="button"
          class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md hover:bg-accent text-left transition-colors cursor-pointer"
          onclick={() => onNavigate(`/content/${col.id}/new`)}
        >
          <svg class="size-3.5 text-muted-foreground" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z"></path><polyline points="14 2 14 8 20 8"></polyline></svg>
          <span>{t('nav.newOf', { label: collectionLabel(col.id, col.label, col.labels) })}</span>
        </button>
      {/each}
    </div>
  {/if}
</div>
