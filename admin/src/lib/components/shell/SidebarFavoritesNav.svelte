<script lang="ts">
  import { onMount } from 'svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { favoritesStore } from '$lib/stores/favorites.svelte';

  interface Props {
    open: boolean;
    currentPath: string;
    onNavigate: (path: string) => void;
  }

  let { open, currentPath, onNavigate }: Props = $props();
  let collapsed = $state(false);

  onMount(() => {
    void favoritesStore.load();
  });

  async function handleUnpin(id: string, e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    try {
      await favoritesStore.remove(id);
    } catch {
      // Leave item intact if server request fails.
    }
  }
</script>

{#if favoritesStore.items.length > 0 && open}
  <div class="space-y-0.5 pb-1" data-testid="sidebar-favorites">
    <button
      type="button"
      onclick={() => { collapsed = !collapsed; }}
      class="flex w-full items-center justify-between px-2 py-1 text-[11px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
    >
      <span class="inline-flex items-center gap-1">
        <span aria-hidden="true">★</span>
        <span>{t('nav.favorites')}</span>
      </span>
      <span class="text-[10px]">{collapsed ? '+' : '−'}</span>
    </button>

    {#if !collapsed}
      <div class="flex flex-col gap-0.5">
        {#each favoritesStore.items as fav (fav.id)}
          {@const active = currentPath === fav.path}
          <div class="group flex items-center gap-1 rounded-md px-2 h-7 transition-colors {active ? 'bg-sidebar-accent text-sidebar-accent-foreground font-medium' : 'text-sidebar-foreground/80 hover:bg-sidebar-accent/60 hover:text-sidebar-accent-foreground'}">
            <a
              href="/admin{fav.path}"
              onclick={(e) => {
                e.preventDefault();
                onNavigate(fav.path);
              }}
              class="flex-1 min-w-0 truncate text-xs"
              title={fav.label}
            >{fav.label}</a>
            <button
              type="button"
              aria-label={t('nav.unpinFavorite', { label: fav.label })}
              title={t('schema.favorites.unpin')}
              onclick={(e) => handleUnpin(fav.id, e)}
              class="opacity-0 group-hover:opacity-75 hover:!opacity-100 size-4 shrink-0 inline-flex items-center justify-center rounded text-muted-foreground hover:text-foreground cursor-pointer"
            >×</button>
          </div>
        {/each}
      </div>
    {/if}
  </div>
{/if}
