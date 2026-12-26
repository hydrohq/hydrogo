// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { handleDemoRequest } from './mockApi';
import { ERP_COMMERCE_RESOURCES } from './erpSeedData';

describe('demo mockApi v0.23.0 showcase', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('serves v0.23.0 metadata, declarative dashboards, and live collection aggregates', async () => {
    await handleDemoRequest('/auth/login', { method: 'POST', body: '{}' });

    const sys = await handleDemoRequest<{ data: { version: string; modules: Record<string, boolean> } }>('/api/v1/admin/system/info');
    expect(sys.data.version).toBe('0.23.0');
    expect(sys.data.modules.workflows).toBe(true);
    expect(sys.data.modules.ledger).toBe(true);
    expect(sys.data.modules.commerce).toBe(true);

    const dash = await handleDemoRequest<{ data: { dashboard: { id: string; widgets: unknown[] } } }>('/api/v1/admin/dashboards/operations');
    expect(dash.data.dashboard.id).toBe('operations');
    expect(dash.data.dashboard.widgets.length).toBeGreaterThanOrEqual(7);

    const agg = await handleDemoRequest<{ data: { total: { count: number; sums: Record<string, string> }; groups: Array<{ key: string; count: number }> } }>(
      '/api/v1/admin/content/invoices/aggregate?metrics=count,sum:total&group_by=status'
    );
    expect(agg.data.total.count).toBe(5);
    expect(agg.data.total.sums.total).toBe('6731.15');
    expect(agg.data.groups.length).toBeGreaterThanOrEqual(3);
  });

  it('handles approvals, balanced ledger journals, atomic stock deltas, invoice state/amend, and device revocation', async () => {
    await handleDemoRequest('/auth/login', { method: 'POST', body: '{}' });

    const countBefore = await handleDemoRequest<{ data: { count: number } }>('/api/v1/admin/approvals/count');
    expect(countBefore.data.count).toBe(1);

    await handleDemoRequest('/api/v1/admin/approvals/wfa_demo_01/approve', { method: 'POST', body: JSON.stringify({ comment: 'Approved in demo', version: 1 }) });
    const countAfter = await handleDemoRequest<{ data: { count: number } }>('/api/v1/admin/approvals/count');
    expect(countAfter.data.count).toBe(0);

    const adj = await handleDemoRequest<{ data: { available: number } }>('/api/v1/admin/commerce/stock/adjust', {
      method: 'POST',
      body: JSON.stringify({ variant_id: 'var_demo_01', delta: 5, kind: 'restock', note: 'Demo restock' }),
    });
    expect(adj.data.available).toBe(23);

    const moves = await handleDemoRequest<{ data: Array<{ delta: number; note: string }> }>('/api/v1/admin/commerce/stock/var_demo_01/movements');
    expect(moves.data[0].delta).toBe(5);

    const jrn = await handleDemoRequest<{ data: { journal: { id: string } } }>('/api/v1/admin/ledger/journals', {
      method: 'POST',
      body: JSON.stringify({
        memo: 'Demo receipt',
        lines: [
          { account_id: 'lacc_cash', debit_minor: 50000, credit_minor: 0 },
          { account_id: 'lacc_rev', debit_minor: 0, credit_minor: 50000 },
        ],
      }),
    });
    expect(jrn.data.journal.id).toBeTruthy();

    const stateRes = await handleDemoRequest<{ data: { status: string; version: number } }>('/api/v1/admin/content/invoices/inv_005/state', {
      method: 'POST',
      body: JSON.stringify({ to: 'approved', version: 1 }),
    });
    expect(stateRes.data.status).toBe('approved');

    const amendRes = await handleDemoRequest<{ data: { invoice_no: string; status: string; amended_from: string } }>('/api/v1/admin/content/invoices/inv_005/amend', {
      method: 'POST',
      body: JSON.stringify({ version: 2 }),
    });
    expect(amendRes.data.status).toBe('draft');
    expect(amendRes.data.amended_from).toBe('inv_005');

    await handleDemoRequest('/api/v1/admin/account/devices/ios-ipad-01', { method: 'DELETE' });
    const devs = await handleDemoRequest<{ data: { devices: Array<{ device_id: string }> } }>('/api/v1/admin/account/devices');
    expect(devs.data.devices.some((d) => d.device_id === 'ios-ipad-01')).toBe(false);
  });

  it('routes every ERP demo collection to its own content endpoint', async () => {
    const routed = ERP_COMMERCE_RESOURCES.filter((c) => c.api_path);
    const paths = routed.map((c) => c.api_path);
    expect(new Set(paths).size).toBe(routed.length);
    for (const col of routed) {
      expect(col.api_path).toBe(`/api/v1/admin/content/${col.id}`);
    }

    await handleDemoRequest('/auth/login', { method: 'POST', body: '{}' });
    const categories = await handleDemoRequest<{ data: Array<{ id: string; slug: string }> }>(
      '/api/v1/admin/content/categories'
    );
    expect(categories.data.map((r) => r.id)).toEqual(['cat_apparel', 'cat_accessories']);
    const products = await handleDemoRequest<{ data: Array<{ id: string; name: string }> }>(
      '/api/v1/admin/content/products'
    );
    expect(products.data.map((r) => r.id)).toEqual(['prd_01', 'prd_02']);
  });

  it('supports HG-49 compound filters, filtered aggregates, and saved views CRUD', async () => {
    await handleDemoRequest('/auth/login', { method: 'POST', body: '{}' });

    const filtered = await handleDemoRequest<{ data: Array<{ invoice_no: string }> }>(
      '/api/v1/admin/content/invoices?filter[total][gte]=1200&filter[status][ne]=draft'
    );
    expect(filtered.data.map((r) => r.invoice_no)).toEqual(['INV-2026-003', 'INV-2026-002', 'INV-2026-001']);

    const filteredAgg = await handleDemoRequest<{ data: { total: { count: number; sums: Record<string, string>; avgs: Record<string, string> } } }>(
      '/api/v1/admin/content/invoices/aggregate?filter[total][gte]=1200&filter[status][ne]=draft&metrics=count,sum:total,avg:total'
    );
    expect(filteredAgg.data.total.count).toBe(3);
    expect(filteredAgg.data.total.sums.total).toBe('4450.75');

    const viaOptionsList = await handleDemoRequest<{ data: Array<{ invoice_no: string }> }>(
      '/api/v1/admin/content/invoices',
      { params: { 'filter[total][gte]': '1200', 'filter[status][ne]': 'draft' } }
    );
    expect(viaOptionsList.data.map((r) => r.invoice_no)).toEqual(['INV-2026-003', 'INV-2026-002', 'INV-2026-001']);

    const viaOptionsAgg = await handleDemoRequest<{ data: { total: { count: number; sums: Record<string, string> } } }>(
      '/api/v1/admin/content/invoices/aggregate',
      { params: { metrics: 'count,sum:total,avg:total', group_by: 'status', 'filter[total][gte]': '1200', 'filter[status][ne]': 'draft' } }
    );
    expect(viaOptionsAgg.data.total.count).toBe(3);
    expect(viaOptionsAgg.data.total.sums.total).toBe('4450.75');

    const containsRes = await handleDemoRequest<{ data: Array<{ customer_name: string }> }>(
      '/api/v1/admin/content/invoices?filter[customer_name][contains]=northstar'
    );
    expect(containsRes.data.length).toBe(2);

    const listViews = await handleDemoRequest<{ data: Array<{ id: string; name: string }> }>(
      '/api/v1/admin/content/invoices/saved-views'
    );
    expect(listViews.data.some((v) => v.name === 'High Value Active')).toBe(true);

    const createdView = await handleDemoRequest<{ data: { id: string; name: string } }>(
      '/api/v1/admin/content/invoices/saved-views',
      { method: 'POST', body: JSON.stringify({ name: 'Paid > 1500', shared: true, config: { filters: [{ field: 'total', op: 'gt', value: '1500' }] } }) }
    );
    expect(createdView.data.name).toBe('Paid > 1500');

    await handleDemoRequest(`/api/v1/admin/content/invoices/saved-views/${createdView.data.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name: 'Big Paid' }),
    });
    const afterUpdate = await handleDemoRequest<{ data: Array<{ name: string }> }>('/api/v1/admin/content/invoices/saved-views');
    expect(afterUpdate.data.some((v) => v.name === 'Big Paid')).toBe(true);

    await handleDemoRequest(`/api/v1/admin/content/invoices/saved-views/${createdView.data.id}`, { method: 'DELETE' });
    const afterDel = await handleDemoRequest<{ data: Array<{ id: string }> }>('/api/v1/admin/content/invoices/saved-views');
    expect(afterDel.data.some((v) => v.id === createdView.data.id)).toBe(false);
  });
});
