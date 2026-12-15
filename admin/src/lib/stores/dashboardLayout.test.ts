// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import {
  buildDefaultDashboardTabs,
  dashboardLayout,
  type DashboardContextFlags,
} from './dashboardLayout.svelte';

const STORE_FLAGS: DashboardContextFlags = {
  hasCommerce: true,
  hasWorkflows: true,
  hasInvoices: true,
  hasPages: true,
  hasNews: true,
};

const CMS_FLAGS: DashboardContextFlags = {
  hasCommerce: false,
  hasWorkflows: false,
  hasInvoices: false,
  hasPages: true,
  hasNews: true,
};

describe('dashboardLayout', () => {
  beforeEach(() => {
    localStorage.clear();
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
