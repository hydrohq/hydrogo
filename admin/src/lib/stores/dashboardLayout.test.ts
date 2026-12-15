// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import {
  buildDefaultDashboardTabs,
  dashboardLayout,
  dashboardTabLabel,
  type DashboardContextFlags,
} from './dashboardLayout.svelte';

const STORE_FLAGS: DashboardContextFlags = {
  hasCommerce: true,
  hasWorkflows: true,
  hasInvoices: true,
  hasPages: true,
  hasNews: true,
  hasOverviewStats: true,
  canViewAudit: true,
};

const CMS_FLAGS: DashboardContextFlags = {
  hasCommerce: false,
  hasWorkflows: false,
  hasInvoices: false,
  hasPages: true,
  hasNews: true,
  hasOverviewStats: true,
  canViewAudit: true,
};

const PUBLIC_FLAGS: DashboardContextFlags = {
  hasCommerce: false,
  hasWorkflows: false,
  hasInvoices: false,
  hasPages: false,
  hasNews: false,
  hasOverviewStats: false,
  canViewAudit: false,
};

describe('dashboardLayout', () => {
  beforeEach(() => {
    localStorage.clear();
    dashboardLayout.init(STORE_FLAGS, true, '');
    dashboardLayout.resetAll(STORE_FLAGS);
  });

  it('builds tailored default tabs for commerce and CMS setups', () => {
    const storeTabs = buildDefaultDashboardTabs(STORE_FLAGS);
    expect(storeTabs.map((t) => t.id)).toEqual(['overview', 'revenue', 'operations']);
    expect(storeTabs[0].cards.length).toBeGreaterThanOrEqual(12);

    const cmsTabs = buildDefaultDashboardTabs(CMS_FLAGS);
    expect(cmsTabs.map((t) => t.id)).toEqual(['overview']);
    expect(cmsTabs[0].cards.some((c) => c.cardId === 'chart_traffic_trend')).toBe(true);
  });

  it('filters default cards by module and permission flags', () => {
    const cmsTabs = buildDefaultDashboardTabs(CMS_FLAGS);
    expect(cmsTabs[0].cards.some((c) => c.cardId === 'kpi_pages_published')).toBe(true);
    expect(cmsTabs[0].cards.some((c) => c.cardId === 'list_recent_activity')).toBe(true);

    const publicTabs = buildDefaultDashboardTabs(PUBLIC_FLAGS);
    const ids = publicTabs[0].cards.map((c) => c.cardId);
    expect(ids).not.toContain('kpi_pages_published');
    expect(ids).not.toContain('kpi_news_published');
    expect(ids).not.toContain('chart_content_mix');
    expect(ids).not.toContain('list_recent_activity');
    expect(ids).not.toContain('kpi_members_visitors');
    expect(ids).not.toContain('kpi_runtime_requests');
    expect(ids).not.toContain('chart_traffic_trend');
  });

  it('hides admin-only overview stats cards from non-admin editors', () => {
    const editorFlags: DashboardContextFlags = {
      hasCommerce: true,
      hasWorkflows: true,
      hasInvoices: true,
      hasPages: true,
      hasNews: true,
      hasOverviewStats: false,
      canViewAudit: false,
    };
    const editorCards = buildDefaultDashboardTabs(editorFlags).flatMap((t) => t.cards.map((c) => c.cardId));
    for (const hidden of [
      'kpi_pages_published',
      'kpi_news_published',
      'kpi_members_visitors',
      'kpi_runtime_requests',
      'chart_traffic_trend',
      'chart_content_mix',
      'list_recent_activity',
    ]) {
      expect(editorCards).not.toContain(hidden);
    }
    expect(editorCards).toContain('kpi_revenue_14d');
  });

  it('migrates the legacy unscoped layout once and removes the old keys', () => {
    const legacyTabs = [
      {
        id: 'overview',
        name: 'Overview',
        builtin: true,
        cards: [
          { uid: 'legacy_1', cardId: 'kpi_revenue_14d', w: 3, h: 2 },
          { uid: 'legacy_retired', cardId: 'retired_card', w: 4, h: 4 },
        ],
      },
      {
        id: 'custom_tab',
        name: 'Legacy Custom',
        builtin: false,
        cards: [{ uid: 'legacy_2', cardId: 'kpi_revenue_today', w: 4, h: 2 }],
      },
    ];
    localStorage.setItem('hydro_admin_dashboard_tabs_v1', JSON.stringify(legacyTabs));
    localStorage.setItem('hydro_admin_dashboard_active_tab_v1', 'custom_tab');

    dashboardLayout.init(STORE_FLAGS, true, 'https://one.example:user-a');
    expect(dashboardLayout.tabs.some((t) => t.name === 'Legacy Custom')).toBe(true);
    expect(dashboardLayout.activeTabId).toBe('custom_tab');
    expect(dashboardLayout.tabs[0].cards.map((c) => c.cardId)).toEqual(['kpi_revenue_14d']);
    expect(localStorage.getItem('hydro_admin_dashboard_tabs_v1')).toBeNull();
    expect(localStorage.getItem('hydro_admin_dashboard_active_tab_v1')).toBeNull();
    expect(localStorage.getItem('hydro_admin_dashboard_tabs_v1:https://one.example:user-a')).toContain('Legacy Custom');

    dashboardLayout.init(STORE_FLAGS, true, 'https://one.example:user-b');
    expect(dashboardLayout.tabs.some((t) => t.name === 'Legacy Custom')).toBe(false);
  });

  it('preserves the legacy admin layout when a non-admin opens the dashboard first', () => {
    const legacyTabs = [
      {
        id: 'overview',
        name: 'Overview',
        builtin: true,
        cards: [
          { uid: 'legacy_rev', cardId: 'kpi_revenue_14d', w: 3, h: 2 },
          { uid: 'legacy_audit', cardId: 'list_recent_activity', w: 4, h: 6 },
        ],
      },
      {
        id: 'founder_view',
        name: 'Founder View',
        builtin: false,
        cards: [{ uid: 'legacy_founder', cardId: 'kpi_revenue_14d', w: 6, h: 2 }],
      },
    ];
    localStorage.setItem('hydro_admin_dashboard_tabs_v1', JSON.stringify(legacyTabs));
    localStorage.setItem('hydro_admin_dashboard_active_tab_v1', 'founder_view');

    const editorFlags: DashboardContextFlags = {
      hasCommerce: true,
      hasWorkflows: true,
      hasInvoices: true,
      hasPages: false,
      hasNews: false,
      hasOverviewStats: false,
      canViewAudit: false,
    };
    dashboardLayout.init(editorFlags, true, 'https://one.example:editor');
    expect(dashboardLayout.tabs.some((t) => t.name === 'Founder View')).toBe(true);
    expect(dashboardLayout.tabs.flatMap((t) => t.cards.map((c) => c.cardId))).not.toContain('list_recent_activity');
    expect(localStorage.getItem('hydro_admin_dashboard_tabs_v1')).not.toBeNull();

    dashboardLayout.init(STORE_FLAGS, true, 'https://one.example:admin');
    const adminTabs = dashboardLayout.tabs;
    expect(adminTabs.some((t) => t.name === 'Founder View')).toBe(true);
    expect(adminTabs.flatMap((t) => t.cards.map((c) => c.cardId))).toContain('list_recent_activity');
    expect(dashboardLayout.activeTabId).toBe('founder_view');
    expect(localStorage.getItem('hydro_admin_dashboard_tabs_v1')).toBeNull();
    expect(localStorage.getItem('hydro_admin_dashboard_active_tab_v1')).toBeNull();
  });

  it('keeps legacy tabs when a non-admin reloads without a legacy active-tab key', () => {
    const legacyTabs = [
      {
        id: 'overview',
        name: 'Overview',
        builtin: true,
        cards: [{ uid: 'legacy_rev', cardId: 'kpi_revenue_14d', w: 3, h: 2 }],
      },
      {
        id: 'founder_view',
        name: 'Founder View',
        builtin: false,
        cards: [{ uid: 'legacy_audit', cardId: 'list_recent_activity', w: 4, h: 6 }],
      },
    ];
    localStorage.setItem('hydro_admin_dashboard_tabs_v1', JSON.stringify(legacyTabs));
    // No hydro_admin_dashboard_active_tab_v1: the old version never wrote one.

    const editorFlags: DashboardContextFlags = {
      hasCommerce: true,
      hasWorkflows: true,
      hasInvoices: true,
      hasPages: false,
      hasNews: false,
      hasOverviewStats: false,
      canViewAudit: false,
    };
    dashboardLayout.init(editorFlags, true, 'https://one.example:editor');
    expect(dashboardLayout.tabs.some((t) => t.name === 'Founder View')).toBe(true);
    expect(localStorage.getItem('hydro_admin_dashboard_tabs_v1')).not.toBeNull();

    // Reloading as the same editor must not treat the already-copied legacy as unusable.
    dashboardLayout.init(editorFlags, true, 'https://one.example:editor');
    expect(localStorage.getItem('hydro_admin_dashboard_tabs_v1')).not.toBeNull();

    dashboardLayout.init(STORE_FLAGS, true, 'https://one.example:admin');
    expect(dashboardLayout.tabs.some((t) => t.name === 'Founder View')).toBe(true);
    expect(dashboardLayout.tabs.flatMap((t) => t.cards.map((c) => c.cardId))).toContain('list_recent_activity');
    expect(localStorage.getItem('hydro_admin_dashboard_tabs_v1')).toBeNull();
  });

  it('skips retired or unavailable stored cards and scopes storage per user and project', () => {
    const scopeA = 'https://one.example:user-a';
    const scopeB = 'https://one.example:user-b';
    const scopeFlags: DashboardContextFlags = { ...PUBLIC_FLAGS, hasOverviewStats: true };
    dashboardLayout.init(scopeFlags, true, scopeA);
    const customId = dashboardLayout.addTab('Public custom');
    dashboardLayout.addCard(customId, 'kpi_members_visitors', 3, 2);
    const key = `hydro_admin_dashboard_tabs_v1:${scopeA}`;
    const stored = JSON.parse(localStorage.getItem(key) || '[]');
    stored[0].cards.push({ uid: 'stale_unknown', cardId: 'retired_card', w: 4, h: 4 });
    stored[0].cards.push({ uid: 'stale_pages', cardId: 'kpi_pages_published', w: 3, h: 2 });
    localStorage.setItem(key, JSON.stringify(stored));

    dashboardLayout.init(scopeFlags, true, scopeA);
    const cards = dashboardLayout.tabs.flatMap((t) => t.cards.map((c) => c.cardId));
    expect(cards).not.toContain('retired_card');
    expect(cards).not.toContain('kpi_pages_published');
    expect(cards).toContain('kpi_members_visitors');

    dashboardLayout.init(scopeFlags, true, scopeB);
    expect(dashboardLayout.tabs.some((t) => t.name === 'Public custom')).toBe(false);
  });

  it('shows custom names for renamed built-in tabs and localized duplicate suffixes', () => {
    const translate = (key: string) => ({ 'dashboard.studio.tabOverview': 'Genel Bakış' })[key] ?? key;
    const tabs = buildDefaultDashboardTabs(STORE_FLAGS);
    expect(dashboardTabLabel(tabs[0], translate)).toBe('Genel Bakış');
    const renamed = { ...tabs[0], name: 'Satış Panosu' };
    expect(dashboardTabLabel(renamed, translate)).toBe('Satış Panosu');

    dashboardLayout.resetAll(STORE_FLAGS);
    const dupId = dashboardLayout.duplicateTab('overview', 'Kopya');
    expect(dashboardLayout.tabs.find((t) => t.id === dupId)?.name).toBe('Overview (Kopya)');
    const localizedDupId = dashboardLayout.duplicateTab('overview', 'Kopyala', 'Genel Bakış');
    expect(dashboardLayout.tabs.find((t) => t.id === localizedDupId)?.name).toBe('Genel Bakış (Kopyala)');
  });

  it('supports adding, renaming, duplicating, and deleting dashboard tabs', () => {
    const newId = dashboardLayout.addTab('Executive');
    expect(dashboardLayout.activeTabId).toBe(newId);
    dashboardLayout.renameTab(newId, 'Founder View');
    expect(dashboardLayout.tabs.find((t) => t.id === newId)?.name).toBe('Founder View');

    const dupId = dashboardLayout.duplicateTab('overview', 'Copy');
    expect(dupId).toBeTruthy();
    expect(dashboardLayout.tabs.find((t) => t.id === dupId)?.name).toBe('Overview (Copy)');

    dashboardLayout.deleteTab(newId);
    expect(dashboardLayout.tabs.some((t) => t.id === newId)).toBe(false);
  });

  it('adds, resizes, reorders, duplicates, and removes cards cleanly', () => {
    const uid = dashboardLayout.addCard('overview', 'kpi_low_stock', 3, 2);
    const before = dashboardLayout.activeTab!.cards.length;
    expect(dashboardLayout.activeTab!.cards.at(-1)?.uid).toBe(uid);

    dashboardLayout.resizeCard('overview', uid, 6, 2);
    expect(dashboardLayout.activeTab!.cards.find((c) => c.uid === uid)?.w).toBe(6);

    dashboardLayout.duplicateCard('overview', uid);
    expect(dashboardLayout.activeTab!.cards.length).toBe(before + 1);

    dashboardLayout.moveCard('overview', 0, 2);
    expect(dashboardLayout.activeTab!.cards[2].cardId).toBe('kpi_revenue_14d');

    dashboardLayout.removeCard('overview', uid);
    expect(dashboardLayout.activeTab!.cards.some((c) => c.uid === uid)).toBe(false);
  });

  it('persists layout across init reloads', () => {
    const id = dashboardLayout.addTab('Saved Custom');
    dashboardLayout.addCard(id, 'kpi_revenue_today', 4, 2);
    dashboardLayout.init(STORE_FLAGS, true);
    expect(dashboardLayout.tabs.some((t) => t.name === 'Saved Custom')).toBe(true);
    expect(dashboardLayout.activeTabId).toBe(id);
  });
});
