import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '$lib/api/client';
import type { DashboardContextFlags } from '$lib/stores/dashboardLayout.svelte';
import { fetchDashboardSnapshot } from './dashboardData';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      ...actual.api,
      get: vi.fn(),
    },
  };
});

const ALL_FLAGS: DashboardContextFlags = {
  hasCommerce: true,
  hasWorkflows: true,
  hasInvoices: true,
  hasPages: true,
  hasNews: true,
  hasOverviewStats: true,
  canViewAudit: true,
};

const NO_PERMISSION_FLAGS: DashboardContextFlags = {
  hasCommerce: false,
  hasWorkflows: false,
  hasInvoices: false,
  hasPages: false,
  hasNews: false,
  hasOverviewStats: false,
  canViewAudit: false,
};

describe('fetchDashboardSnapshot', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    vi.mocked(api.get).mockImplementation(async (endpoint: string) => {
      if (endpoint === '/api/v1/admin/dashboard') return { data: { content: { pages_published: 2, news_published: 1 } } } as never;
      if (endpoint === '/api/v1/admin/audit') {
        return { data: [{ id: 'a1', action: 'content.updated', target: 'x', actor: 'admin@example.com', at: '2026-12-15T10:00:00Z' }] } as never;
      }
      if (endpoint === '/api/v1/admin/commerce/orders') return { data: [] } as never;
      if (endpoint === '/api/v1/admin/commerce/refunds-required/count') return { data: { count: 0 } } as never;
      if (endpoint === '/api/v1/admin/commerce/stock/low') return { data: [] } as never;
      if (endpoint === '/api/v1/admin/approvals') return { data: [] } as never;
      if (endpoint === '/api/v1/admin/content/invoices') return { data: [] } as never;
      return { data: [] } as never;
    });
  });

  it('does not request commerce, workflow, invoice, or audit endpoints without permissions', async () => {
    const snapshot = await fetchDashboardSnapshot(NO_PERMISSION_FLAGS);
    const endpoints = vi.mocked(api.get).mock.calls.map(([endpoint]) => endpoint);
    expect(endpoints).toEqual(['/api/v1/admin/dashboard']);
    expect(snapshot.partialError).toBe(false);
    expect(snapshot.audit).toEqual([]);
  });

  it('loads permission-gated data and keeps the audit `at` timestamp', async () => {
    const snapshot = await fetchDashboardSnapshot(ALL_FLAGS);
    const endpoints = vi.mocked(api.get).mock.calls.map(([endpoint]) => endpoint);
    expect(endpoints).toContain('/api/v1/admin/audit');
    expect(endpoints).toContain('/api/v1/admin/commerce/orders');
    expect(endpoints).toContain('/api/v1/admin/approvals');
    expect(endpoints).toContain('/api/v1/admin/content/invoices');
    expect(snapshot.audit[0].at).toBe('2026-12-15T10:00:00Z');
    expect(snapshot.partialError).toBe(false);
  });

  it('does not treat a 403 as a dashboard load failure', async () => {
    vi.mocked(api.get).mockRejectedValue({ status: 403 });
    const snapshot = await fetchDashboardSnapshot(ALL_FLAGS);
    expect(snapshot.partialError).toBe(false);
    expect(snapshot.orders).toEqual([]);
  });

  it('still flags unexpected server errors', async () => {
    vi.mocked(api.get).mockRejectedValue({ status: 500 });
    const snapshot = await fetchDashboardSnapshot(ALL_FLAGS);
    expect(snapshot.partialError).toBe(true);
  });
});
