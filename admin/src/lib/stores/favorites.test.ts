// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '$lib/api/client';
import { favoritesStore } from './favorites.svelte';

describe('favoritesStore', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    favoritesStore.items = [];
    favoritesStore.loaded = false;
    favoritesStore.loading = false;
  });

  it('loads, toggles on/off, and removes favorites', async () => {
    const item = {
      id: 'fav-1',
      kind: 'record' as const,
      label: 'Order #1',
      path: '/commerce/orders/1',
      position: 0,
      created_at: '2026-01-01T00:00:00Z',
    };
    vi.spyOn(api, 'get').mockResolvedValueOnce({ data: [item] } as never);
    await favoritesStore.load();
    expect(favoritesStore.loaded).toBe(true);
    expect(favoritesStore.isPinned('/commerce/orders/1')).toBe(true);
    // Second load without force skips request.
    await favoritesStore.load();

    vi.spyOn(api, 'delete').mockResolvedValueOnce(undefined as never);
    const pinnedAfterOff = await favoritesStore.toggle({ kind: 'record', label: item.label, path: item.path });
    expect(pinnedAfterOff).toBe(false);
    expect(favoritesStore.isPinned(item.path)).toBe(false);

    vi.spyOn(api, 'post').mockResolvedValueOnce({ data: item } as never);
    const pinnedAfterOn = await favoritesStore.toggle({ kind: 'record', label: item.label, path: item.path });
    expect(pinnedAfterOn).toBe(true);
    expect(favoritesStore.byPath(item.path)?.id).toBe('fav-1');
  });

  it('handles load failure cleanly', async () => {
    vi.spyOn(api, 'get').mockRejectedValueOnce(new Error('boom'));
    await favoritesStore.load(true);
    expect(favoritesStore.items).toEqual([]);
    expect(favoritesStore.loading).toBe(false);
  });
});
