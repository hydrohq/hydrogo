import type { AdminAppWorkspace } from '$lib/api/types';

const STORAGE_KEY = 'hydro_admin_workspace';

function readStoredId(): string {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.getItem === 'function') {
      return localStorage.getItem(STORAGE_KEY) || '';
    }
  } catch {
    // ignore storage errors in restricted environments
  }
  return '';
}

function writeStoredId(id: string): void {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.setItem === 'function') {
      if (id) localStorage.setItem(STORAGE_KEY, id);
      else localStorage.removeItem(STORAGE_KEY);
    }
  } catch {
    // ignore storage errors
  }
}

class WorkspaceStore {
  selectedId = $state<string>(readStoredId());

  select(id: string): void {
    this.selectedId = id;
    writeStoredId(id);
  }

  resolve(workspaces: AdminAppWorkspace[] | undefined): AdminAppWorkspace | null {
    if (!workspaces || workspaces.length === 0) return null;
    if (this.selectedId) {
      const match = workspaces.find((ws) => ws.id === this.selectedId);
      if (match) return match;
    }
    return workspaces[0];
  }
}

export const workspaceStore = new WorkspaceStore();
