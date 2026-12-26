<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { favoritesStore } from '$lib/stores/favorites.svelte';

  interface Props {
    kind: 'record' | 'saved_view' | 'collection';
    collectionId?: string;
    targetId?: string;
    label: string;
    path: string;
    compact?: boolean;
  }

  let { kind, collectionId, targetId, label, path, compact = false }: Props = $props();
  let busy = $state(false);
  const pinned = $derived(favoritesStore.isPinned(path));

  async function handleToggle(e: MouseEvent) {
    e.stopPropagation();
    if (busy || !path || !label) return;
    busy = true;
    try {
      await favoritesStore.toggle({
        kind,
        collection_id: collectionId,
        target_id: targetId,
        label: label.slice(0, 120),
        path,
      });
    } catch {
      // Keep previous pin state on error.
    } finally {
      busy = false;
    }
  }
</script>

<button
  type="button"
  disabled={busy}
  aria-pressed={pinned}
  aria-label={pinned ? t('schema.favorites.unpin') : t('schema.favorites.pin')}
  title={pinned ? t('schema.favorites.unpin') : t('schema.favorites.pin')}
  data-testid="favorite-pin-button"
  onclick={handleToggle}
  class="{compact ? 'size-7' : 'h-8 px-2.5 gap-1.5'} inline-flex items-center justify-center rounded-md border border-input bg-background hover:bg-accent text-xs font-medium transition-colors cursor-pointer disabled:opacity-50 {pinned ? 'text-amber-500 border-amber-500/40' : 'text-muted-foreground hover:text-foreground'}"
>
  <span class="text-sm leading-none" aria-hidden="true">{pinned ? '★' : '☆'}</span>
  {#if !compact}
    <span class="hidden sm:inline">{pinned ? t('schema.favorites.pinned') : t('schema.favorites.pin')}</span>
  {/if}
</button>
