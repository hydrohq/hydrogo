import { api } from '$lib/api/client';
import type {
  AdminBadge,
  AdminQueueGroup,
  AdminSidebarDataResponse,
  ApiResponse,
} from '$lib/api/types';

class SidebarDataState {
  badges = $state<Record<string, AdminBadge>>({});
  queues = $state<AdminQueueGroup[]>([]);
  loading = $state(false);
  loaded = $state(false);
  private inflight: Promise<void> | null = null;

  badgeFor(key?: string): AdminBadge | null {
    if (!key) return null;
    const badge = this.badges[key];
    if (!badge) return null;
    if ((badge.count ?? 0) <= 0 && !(badge.text && badge.text.trim())) {
      return null;
    }
    return badge;
  }

  load(): Promise<void> {
    if (this.inflight) return this.inflight;
    this.inflight = this.fetchData().finally(() => {
      this.inflight = null;
    });
    return this.inflight;
  }

  refresh(): Promise<void> {
    return this.load();
  }

  reset() {
    this.badges = {};
    this.queues = [];
    this.loaded = false;
  }

  private async fetchData(): Promise<void> {
    this.loading = true;
    try {
      const res = await api.get<ApiResponse<AdminSidebarDataResponse>>('/api/v1/admin/sidebar-data');
      if (res?.data) {
        this.badges = res.data.badges || {};
        this.queues = Array.isArray(res.data.queues) ? res.data.queues : [];
        this.loaded = true;
      }
    } catch {
      // Non-fatal: sidebar badges and queues stay empty if endpoint is unavailable.
    } finally {
      this.loading = false;
    }
  }
}

export const sidebarData = new SidebarDataState();
