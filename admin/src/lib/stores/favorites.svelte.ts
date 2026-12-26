import { api } from '$lib/api/client';
import type { ApiResponse } from '$lib/api/types';

export interface FavoriteItem {
  id: string;
  kind: 'record' | 'saved_view' | 'collection';
  collection_id?: string;
  target_id?: string;
  label: string;
  path: string;
  position: number;
  created_at: string;
}

class FavoritesStore {
  items = $state<FavoriteItem[]>([]);
  loaded = $state(false);
  loading = $state(false);

  async load(force = false): Promise<void> {
    if (this.loading || (this.loaded && !force)) return;
    this.loading = true;
    try {
      const res = await api.get<ApiResponse<FavoriteItem[]>>('/api/v1/admin/favorites');
      this.items = Array.isArray(res?.data) ? res.data : [];
      this.loaded = true;
    } catch {
      this.items = [];
    } finally {
      this.loading = false;
    }
  }

  byPath(path: string): FavoriteItem | undefined {
    return this.items.find((item) => item.path === path);
  }

  isPinned(path: string): boolean {
    return Boolean(this.byPath(path));
  }

  async toggle(input: {
    kind: 'record' | 'saved_view' | 'collection';
    collection_id?: string;
    target_id?: string;
    label: string;
    path: string;
  }): Promise<boolean> {
    const existing = this.byPath(input.path);
    if (existing) {
      await this.remove(existing.id);
      return false;
    }
    const res = await api.post<ApiResponse<FavoriteItem>>('/api/v1/admin/favorites', input);
    if (res?.data) {
      const next = this.items.filter((i) => i.id !== res.data.id && i.path !== res.data.path);
      this.items = [...next, res.data];
    }
    return true;
  }

  async remove(id: string): Promise<void> {
    await api.delete(`/api/v1/admin/favorites/${encodeURIComponent(id)}`);
    this.items = this.items.filter((item) => item.id !== id);
  }
}

export const favoritesStore = new FavoritesStore();
