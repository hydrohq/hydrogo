import { afterEach, describe, expect, it } from 'vitest';
import {
  getExtensionNavItems,
  getExtensionWidgets,
  matchExtensionPath,
  matchExtensionRoute,
  mergeSidebarGroups,
  registerAdminExtension,
  resetRuntimeExtensionsForTest,
  unregisterAdminExtension,
} from './registry';

const DummyView = async () => ({ default: {} as any });

describe('admin extension registry', () => {
  afterEach(() => {
    resetRuntimeExtensionsForTest();
  });

  it('matches exact and :param extension routes with role and permission checks', () => {
    registerAdminExtension({
      id: 'erp-core',
      name: 'ERP Core',
      routes: [
        { path: '/schedule', title: 'Schedule', component: DummyView },
        { path: '/clients/:id', title: 'Client Detail', component: DummyView, permission: 'admin.content.read' },
        { path: '/admin-only', title: 'Admin Only', component: DummyView, roles: ['admin'] },
      ],
      navItems: [
        { id: 'nav-schedule', group: 'Workspace', label: 'Schedule', path: '/schedule', icon: 'calendar', badgeKey: 'open', order: 1 },
        { id: 'nav-secret', group: 'Workspace', label: 'Secret', path: '/admin-only', roles: ['admin'], order: 2 },
      ],
      widgets: [
        { id: 'kpi', slot: 'sidebar-bottom', component: DummyView, order: 1 },
        { id: 'hdr', slot: 'header-right', component: DummyView, order: 1 },
      ],
    });

    const match = matchExtensionRoute('/clients/cli_42', 'operator', (p) => p === 'admin.content.read');
    expect(match?.route.title).toBe('Client Detail');
    expect(match?.params).toEqual({ id: 'cli_42' });

    // Missing permission -> rejected
    expect(matchExtensionRoute('/clients/cli_42', 'operator', () => false)).toBeNull();
    // Role restriction -> rejected for operator, allowed for admin
    expect(matchExtensionRoute('/admin-only', 'operator', () => true)).toBeNull();
    expect(matchExtensionRoute('/admin-only', 'admin', () => true)?.route.title).toBe('Admin Only');

    const nav = getExtensionNavItems('operator', () => true);
    expect(nav.map((i) => i.id)).toEqual(['nav-schedule']);

    expect(getExtensionWidgets('sidebar-bottom', 'operator', () => true)).toHaveLength(1);
    expect(getExtensionWidgets('header-right', 'operator', () => true)).toHaveLength(1);

    unregisterAdminExtension('erp-core');
    expect(matchExtensionRoute('/schedule', 'admin', () => true)).toBeNull();
  });

  it('merges server sidebar_groups with local extension nav items without duplicating paths', () => {
    const merged = mergeSidebarGroups(
      [{ id: 'workspace', label: 'Workspace', items: [{ id: 'today', label: 'Today', path: '/today' }] }],
      [
        { id: 'today-dup', group: 'Workspace', label: 'Today Dup', path: '/today' },
        { id: 'sched', group: 'Workspace', label: 'Schedule', path: '/schedule', badgeKey: 'visits' },
        { id: 'fin', group: 'Finance', label: 'Cashbox', path: '/cashbox' },
      ],
    );

    expect(merged).toHaveLength(2);
    expect(merged[0].items.map((i) => i.path)).toEqual(['/today', '/schedule']);
    expect(merged[1].items.map((i) => i.path)).toEqual(['/cashbox']);
  });

  it('matches paths case-accurately while ignoring trailing slashes', () => {
    expect(matchExtensionPath('/orders/:id/', '/orders/123')).toEqual({ id: '123' });
    expect(matchExtensionPath('/orders/:id', '/orders/123/extra')).toBeNull();
  });
});
