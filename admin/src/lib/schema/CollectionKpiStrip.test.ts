// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import type { Collection } from '$lib/api/types';
import { auth } from '$lib/stores/auth.svelte';
import CollectionKpiStrip from './CollectionKpiStrip.svelte';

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

function sampleInvoicesCollection(overrides: Partial<Collection> = {}): Collection {
  return {
    id: 'invoices',
    label: 'Invoices',
    plural: 'Invoices',
    source: 'content_type',
    api_path: '/api/v1/admin/content/invoices',
    fields: [
      { id: 'code', label: 'Code', kind: 'text', searchable: true, visible_in_list: true },
      { id: 'amount', label: 'Amount', kind: 'number', visible_in_list: true },
      {
        id: 'status',
        label: 'Status',
        kind: 'select',
        filterable: true,
        visible_in_list: true,
        options: [
          { label: 'Draft', value: 'draft' },
          { label: 'Paid', value: 'paid' },
        ],
      },
    ],
    state_machine: {
      field: 'status',
      initial: 'draft',
      transitions: [{ from: 'draft', to: 'paid' }],
    },
    ...overrides,
  };
}

describe('CollectionKpiStrip', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    auth.permissions = ['admin.content.read'];
  });

  it('fetches exact decimal aggregate KPIs and renders 4 balanced cards', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        total: {
          count: 14,
          sums: { amount: '123456.78' },
          avgs: { amount: '8818.34' },
        },
        groups: [
          { key: 'draft', count: 5 },
          { key: 'paid', count: 9 },
        ],
      },
    });

    const col = sampleInvoicesCollection();
    const { getByTestId } = render(CollectionKpiStrip, {
      props: {
        collection: col,
        listFields: col.fields,
        endpoint: '/api/v1/admin/content/invoices',
        filterParams: { 'filter[status]': 'paid', search: 'inv' },
      },
    });

    await waitFor(() => {
      const strip = getByTestId('collection-kpi-strip');
      expect(strip.textContent).toContain('14');
      expect(strip.textContent).toContain('123,456.78');
      expect(strip.textContent).toContain('8,818.34');
      expect(strip.textContent).toContain('Paid');
      expect(strip.textContent).toContain('9');
    });

    expect(vi.mocked(api.get)).toHaveBeenCalledWith(
      '/api/v1/admin/content/invoices/aggregate',
      {
        params: {
          'filter[status]': 'paid',
          search: 'inv',
          metrics: 'count,sum:amount,avg:amount',
          group_by: 'status',
        },
      }
    );
  });

  it('omits group_by when candidate select/state field is not filterable', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        total: { count: 3, sums: { amount: '150.00' }, avgs: { amount: '50.00' } },
      },
    });

    const col = sampleInvoicesCollection({
      fields: [
        { id: 'amount', label: 'Amount', kind: 'number', visible_in_list: true },
        { id: 'status', label: 'Status', kind: 'select', filterable: false, options: ['draft', 'paid'] },
      ],
    });

    const { getByTestId } = render(CollectionKpiStrip, {
      props: {
        collection: col,
        listFields: col.fields,
        endpoint: '/api/v1/admin/content/invoices',
        filterParams: {},
      },
    });

    await waitFor(() => expect(getByTestId('collection-kpi-strip')).toBeTruthy());
    expect(vi.mocked(api.get)).toHaveBeenCalledWith(
      '/api/v1/admin/content/invoices/aggregate',
      {
        params: { metrics: 'count,sum:amount,avg:amount' },
      }
    );
  });

  it('respects numeric field read_permission and hides strip on empty or rejected response', async () => {
    vi.mocked(api.get).mockRejectedValue(new Error('Forbidden'));

    const col = sampleInvoicesCollection({
      fields: [
        { id: 'secret_margin', label: 'Margin', kind: 'number', read_permission: 'finance.view' },
        { id: 'status', label: 'Status', kind: 'select', filterable: true, options: ['draft'] },
      ],
    });

    const { queryByTestId } = render(CollectionKpiStrip, {
      props: {
        collection: col,
        listFields: col.fields,
        endpoint: '/api/v1/admin/content/invoices',
        filterParams: {},
      },
    });

    await waitFor(() => {
      expect(vi.mocked(api.get)).toHaveBeenCalledWith(
        '/api/v1/admin/content/invoices/aggregate',
        {
          params: { metrics: 'count', group_by: 'status' },
        }
      );
    });
    expect(queryByTestId('collection-kpi-strip')).toBeNull();
  });
});
