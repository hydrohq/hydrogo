import type { Component } from 'svelte';
import type { AdminAppSidebarGroup } from '$lib/api/types';
import { registerMessages } from '$lib/i18n/index.svelte';

export type ExtensionLoader = () => Promise<{ default: Component<any> }>;

export interface AdminExtensionRoute {
  path: string;
  title?: string;
  component?: ExtensionLoader;
  load?: ExtensionLoader;
  permission?: string;
  roles?: string[];
}

export interface AdminExtensionNavItem {
  id: string;
  group?: string;
  label: string;
  path: string;
  icon?: string;
  badgeKey?: string;
  order?: number;
  permission?: string;
  roles?: string[];
}

export interface AdminExtensionWidget {
  id: string;
  slot: 'sidebar-bottom' | 'header-right';
  component?: ExtensionLoader;
  load?: ExtensionLoader;
  order?: number;
  permission?: string;
  roles?: string[];
}

export interface AdminExtension {
  id: string;
  name?: string;
  routes?: AdminExtensionRoute[];
  navItems?: AdminExtensionNavItem[];
  widgets?: AdminExtensionWidget[];
  /** Optional translations keyed by locale (e.g. { en: { 'my.key': 'Hello' }, tr: { 'my.key': 'Merhaba' } }). */
  messages?: Record<string, Record<string, string>>;
}

export interface MatchedExtensionRoute {
  extension: AdminExtension;
  route: AdminExtensionRoute;
  loader: ExtensionLoader;
  params: Record<string, string>;
}

export interface MatchedExtensionWidget {
  extensionId: string;
  widget: AdminExtensionWidget;
  loader: ExtensionLoader;
}

const discoveredModules = import.meta.glob<{
  default?: AdminExtension;
  extension?: AdminExtension;
}>('../../extensions/*/index.{ts,js}', { eager: true });

const buildExtensions: AdminExtension[] = [];
function registerExtensionMessages(ext: AdminExtension): void {
  if (!ext.messages) return;
  for (const [loc, dict] of Object.entries(ext.messages)) {
    registerMessages(loc, dict);
  }
}

for (const mod of Object.values(discoveredModules)) {
  const ext = mod?.default ?? mod?.extension;
  if (ext && typeof ext.id === 'string' && ext.id.trim()) {
    const normalized = { ...ext, id: ext.id.trim() };
    registerExtensionMessages(normalized);
    buildExtensions.push(normalized);
  }
}

const runtimeExtensions = new Map<string, AdminExtension>();

export function registerAdminExtension(ext: AdminExtension): void {
  if (!ext || !ext.id || !ext.id.trim()) {
    throw new Error('AdminExtension.id is required');
  }
  const normalized: AdminExtension = { ...ext, id: ext.id.trim() };
  registerExtensionMessages(normalized);
  runtimeExtensions.set(normalized.id, normalized);
}

export function unregisterAdminExtension(id: string): void {
  runtimeExtensions.delete((id || '').trim());
}

export function resetRuntimeExtensionsForTest(): void {
  runtimeExtensions.clear();
}

export function getAdminExtensions(): AdminExtension[] {
  const merged = new Map<string, AdminExtension>();
  for (const ext of buildExtensions) {
    merged.set(ext.id, ext);
  }
  for (const [id, ext] of runtimeExtensions) {
    merged.set(id, ext);
  }
  return [...merged.values()];
}

export function normalizeExtensionPath(raw: string): string {
  const trimmed = (raw || '').trim();
  if (!trimmed) return '/';
  let p = trimmed.startsWith('/') ? trimmed : `/${trimmed}`;
  if (p.length > 1 && p.endsWith('/')) {
    p = p.slice(0, -1);
  }
  return p;
}

/** Matches exact paths or dynamic :param patterns such as "/clients/:id". */
export function matchExtensionPath(pattern: string, currentPath: string): Record<string, string> | null {
  const pat = normalizeExtensionPath(pattern);
  const cur = normalizeExtensionPath(currentPath);
  if (pat === cur) return {};

  const patSegs = pat.split('/').filter(Boolean);
  const curSegs = cur.split('/').filter(Boolean);
  if (patSegs.length !== curSegs.length) return null;

  const params: Record<string, string> = {};
  for (let i = 0; i < patSegs.length; i++) {
    const pSeg = patSegs[i];
    const cSeg = curSegs[i];
    if (pSeg.startsWith(':') && pSeg.length > 1) {
      try {
        params[pSeg.slice(1)] = decodeURIComponent(cSeg);
      } catch {
        params[pSeg.slice(1)] = cSeg;
      }
      continue;
    }
    if (pSeg !== cSeg) return null;
  }
  return params;
}

function isAllowedForUser(
  roles: string[] | undefined,
  permission: string | undefined,
  userRole: string | undefined,
  hasPermission: (p: string) => boolean,
): boolean {
  if (roles && roles.length > 0) {
    const normalizedRole = (userRole || '').trim().toLowerCase();
    if (!roles.some((r) => r.trim().toLowerCase() === normalizedRole)) {
      return false;
    }
  }
  if (permission && permission.trim() && !hasPermission(permission.trim())) {
    return false;
  }
  return true;
}

export function getExtensionNavItems(
  userRole: string | undefined,
  hasPermission: (p: string) => boolean,
): AdminExtensionNavItem[] {
  const items: AdminExtensionNavItem[] = [];
  for (const ext of getAdminExtensions()) {
    for (const item of ext.navItems || []) {
      if (!isAllowedForUser(item.roles, item.permission, userRole, hasPermission)) {
        continue;
      }
      items.push({
        ...item,
        group: item.group?.trim() || ext.name?.trim() || 'Extensions',
        path: normalizeExtensionPath(item.path),
      });
    }
  }
  items.sort((a, b) => (a.order ?? 100) - (b.order ?? 100));
  return items;
}

export function getExtensionWidgets(
  slot: 'sidebar-bottom' | 'header-right',
  userRole: string | undefined,
  hasPermission: (p: string) => boolean,
): MatchedExtensionWidget[] {
  const out: MatchedExtensionWidget[] = [];
  for (const ext of getAdminExtensions()) {
    for (const widget of ext.widgets || []) {
      if (widget.slot !== slot) continue;
      const loader = widget.component ?? widget.load;
      if (!loader) continue;
      if (!isAllowedForUser(widget.roles, widget.permission, userRole, hasPermission)) {
        continue;
      }
      out.push({ extensionId: ext.id, widget, loader });
    }
  }
  out.sort((a, b) => (a.widget.order ?? 100) - (b.widget.order ?? 100));
  return out;
}

export function matchExtensionRoute(
  currentPath: string,
  userRole: string | undefined,
  hasPermission: (p: string) => boolean,
): MatchedExtensionRoute | null {
  for (const ext of getAdminExtensions()) {
    for (const route of ext.routes || []) {
      const loader = route.component ?? route.load;
      if (!loader) continue;
      if (!isAllowedForUser(route.roles, route.permission, userRole, hasPermission)) {
        continue;
      }
      const params = matchExtensionPath(route.path, currentPath);
      if (params !== null) {
        return { extension: ext, route, loader, params };
      }
    }
  }
  return null;
}

/** Merges server-provided app_shell groups with compile-time/runtime Svelte extension nav items. */
export function mergeSidebarGroups(
  serverGroups: AdminAppSidebarGroup[] | undefined,
  localItems: AdminExtensionNavItem[],
): AdminAppSidebarGroup[] {
  const groups: AdminAppSidebarGroup[] = (serverGroups || []).map((g) => ({
    ...g,
    items: [...(g.items || [])],
  }));
  const byKey = new Map<string, number>();
  groups.forEach((g, idx) => {
    byKey.set(g.label.trim().toLowerCase(), idx);
    byKey.set(g.id.trim().toLowerCase(), idx);
  });

  for (const item of localItems) {
    const label = item.group?.trim() || 'Extensions';
    const key = label.toLowerCase();
    let idx = byKey.get(key);
    if (idx === undefined) {
      idx = groups.length;
      groups.push({ id: key, label, items: [] });
      byKey.set(key, idx);
    }
    const duplicate = groups[idx].items.some(
      (existing) => existing.id === item.id || normalizeExtensionPath(existing.path) === normalizeExtensionPath(item.path),
    );
    if (!duplicate) {
      groups[idx].items.push({
        id: item.id,
        label: item.label,
        path: item.path,
        icon: item.icon,
        badge_key: item.badgeKey,
        order: item.order,
      });
    }
  }
  return groups;
}
