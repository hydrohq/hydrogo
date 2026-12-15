import type { AdminAppWorkspace, Collection } from '$lib/api/types';

const STORAGE_KEY = 'hydro_admin_workspace';

export const BUILTIN_WS_ALL = '__all';
export const BUILTIN_WS_OPERATIONS = '__operations';
export const BUILTIN_WS_STORE = '__store';
export const BUILTIN_WS_CONTENT = '__content';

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

export type BuiltinWorkspaceLabelKey =
  | 'nav.workspace.all'
  | 'nav.workspace.operations'
  | 'nav.workspace.store'
  | 'nav.workspace.content';

/** Synthesizes perspective workspaces when admin_app.workspaces is not configured. */
export function buildDefaultWorkspaces(
  modules: Record<string, boolean> | undefined,
  collections: Collection[],
  tFn: (key: BuiltinWorkspaceLabelKey) => string
): AdminAppWorkspace[] {
  const mods = modules ?? {};
  const list: AdminAppWorkspace[] = [
    {
      id: BUILTIN_WS_ALL,
      label: tFn('nav.workspace.all'),
      app_mode: false,
      default_route: '/dashboard',
      show_system: true,
    },
  ];
  if (collections.length > 0 || mods.workflows === true || mods.ledger === true) {
    list.push({
      id: BUILTIN_WS_OPERATIONS,
      label: tFn('nav.workspace.operations'),
      app_mode: false,
      default_route: collections[0] ? `/content/${collections[0].id}` : '/workflows',
      show_system: true,
    });
  }
  if (mods.commerce === true) {
    list.push({
      id: BUILTIN_WS_STORE,
      label: tFn('nav.workspace.store'),
      app_mode: false,
      default_route: '/commerce/orders',
      show_system: false,
    });
  }
  if (mods.pages === true || mods.news === true || mods.media === true) {
    list.push({
      id: BUILTIN_WS_CONTENT,
      label: tFn('nav.workspace.content'),
      app_mode: false,
      default_route: mods.pages === true ? '/pages' : mods.news === true ? '/news' : '/media',
      show_system: false,
    });
  }
  return list.length > 1 ? list : [];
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
