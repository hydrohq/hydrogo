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

/** Collections promoted to dedicated Store/Customer navigation, not Documents. */
function hasDedicatedNav(id: string, mods: Record<string, boolean>): boolean {
  if ((id === 'products' || id === 'variants' || id === 'product_images') && mods.commerce === true) return true;
  if ((id === 'categories' || id === 'return_requests') && mods.commerce === true) return true;
  if (id === 'reviews' || id === 'leads') return true;
  return false;
}

/**
 * Synthesizes perspective workspaces when admin_app.workspaces is not configured.
 * Only perspectives with at least one menu item the signed-in user may open are
 * returned, and each default_route is the first visible route of that perspective.
 */
export function buildDefaultWorkspaces(
  modules: Record<string, boolean> | undefined,
  collections: Collection[],
  tFn: (key: BuiltinWorkspaceLabelKey) => string,
  can: (permission: string) => boolean = () => true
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

  const canReadCollection = (c: Collection): boolean => {
    if (c.read_permission) return can(c.read_permission);
    if (c.source === 'content_type' || !c.source) return can('admin.content.read');
    return true;
  };
  const opsCollections = collections.filter(
    (c) => !hasDedicatedNav(c.id, mods) && canReadCollection(c)
  );
  const canOperations = mods.workflows === true && can('admin.operations.manage');
  const opsRoute = canOperations
    ? '/approvals'
    : opsCollections[0]
      ? `/content/${opsCollections[0].id}`
      : '';
  if (opsRoute) {
    list.push({
      id: BUILTIN_WS_OPERATIONS,
      label: tFn('nav.workspace.operations'),
      app_mode: false,
      default_route: opsRoute,
      show_system: true,
    });
  }

  const canStore = can('admin.commerce.read');
  const storeRoutes: string[] = [];
  if (canStore && mods.ledger === true) storeRoutes.push('/ledger');
  if (canStore && mods.commerce === true) {
    const hasProducts = collections.length === 0 || collections.some((c) => c.id === 'products');
    storeRoutes.push(hasProducts ? '/commerce/products' : '/commerce');
  }
  if (mods.members === true && can('admin.members.manage')) storeRoutes.push('/members');
  const reviews = collections.find((c) => c.id === 'reviews');
  if (reviews && canReadCollection(reviews)) storeRoutes.push('/content/reviews');
  const leads = collections.find((c) => c.id === 'leads');
  if (leads && canReadCollection(leads)) storeRoutes.push('/content/leads');
  if (storeRoutes.length > 0) {
    list.push({
      id: BUILTIN_WS_STORE,
      label: tFn('nav.workspace.store'),
      app_mode: false,
      default_route: storeRoutes[0],
      show_system: false,
    });
  }

  const contentRoutes: string[] = [];
  const canContent = can('admin.content.read');
  if (mods.pages === true && canContent) contentRoutes.push('/pages');
  if (mods.news === true && canContent) contentRoutes.push('/news');
  if (mods.media === true && can('admin.media.manage')) contentRoutes.push('/media');
  if (contentRoutes.length > 0) {
    list.push({
      id: BUILTIN_WS_CONTENT,
      label: tFn('nav.workspace.content'),
      app_mode: false,
      default_route: contentRoutes[0],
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
