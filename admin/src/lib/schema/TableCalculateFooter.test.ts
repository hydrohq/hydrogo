// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import type { Collection } from '$lib/api/types';
import { auth } from '$lib/stores/auth.svelte';
import TableCalculateFooter from './TableCalculateFooter.svelte';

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

function buildCollection(): Collection {
  return {
    id: 'invoices',
    label: 'Invoices',
    source: 'content_type',
    api_path: '/api/v1/admin/content/invoices',
    fields: [
      { id: 'code', label: 'Code', kind: 'text', visible_in_list: true },
      { id: 'amount', label: 'Amount', kind: 'number', visible_in_list: true },
      { id: 'secret', label: 'Secret', kind: 'number', private: true, visible_in_list: true },
    ],
  };
}

describe('TableCalculateFooter', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    auth.permissions = ['admin.content.read'];
  });

  it('offers numeric metrics only on numeric columns and renders exact decimal sums', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        total: { count: 4, sums: { amount: '1234.56' }, avgs: { amount: '308.64' } },
      },
    });

    const col = buildCollection();
    const table = document.createElement('table');
    document.body.appendChild(table);

    const { getByLabelText, getByTestId, queryByLabelText } = render(TableCalculateFooter, {
      target: table,
      props: {
        collection: col,
        listFields: col.fields,
        endpoint: '/api/v1/admin/content/invoices',
        bulkEnabled: true,
        hasStatus: false,
        filterParams: { 'filter[status]': 'paid' },
      },
    });

    const codeSelect = getByLabelText('Calculate Code') as HTMLSelectElement;
    const codeOpts = Array.from(codeSelect.options).map((o) => o.value);
    expect(codeOpts).toEqual(['', 'count']);

    const amountSelect = getByLabelText('Calculate Amount') as HTMLSelectElement;
    const amountOpts = Array.from(amountSelect.options).map((o) => o.value);
    expect(amountOpts).toEqual(['', 'count', 'sum', 'avg', 'min', 'max']);

    // Private fields omit selector
    expect(queryByLabelText('Calculate Secret')).toBeNull();

    await fireEvent.change(amountSelect, { target: { value: 'sum' } });

    await waitFor(() => {
      expect(getByTestId('calc-result-amount').textContent).toBe('1,234.56');
    });

    expect(vi.mocked(api.get)).toHaveBeenCalledWith(
      '/api/v1/admin/content/invoices/aggregate',
      {
        params: { 'filter[status]': 'paid', metrics: 'sum:amount' },
      }
    );

    // Clearing selection removes result without calling API again
    vi.mocked(api.get).mockClear();
    await fireEvent.change(amountSelect, { target: { value: '' } });
    expect(() => getByTestId('calc-result-amount')).toThrow();
    expect(vi.mocked(api.get)).not.toHaveBeenCalled();

    table.remove();
  });

  it('falls back cleanly to em-dash on aggregate error', async () => {
    vi.mocked(api.get).mockRejectedValue(new Error('network fail'));
    const col = buildCollection();
    const table = document.createElement('table');
    document.body.appendChild(table);

    const { getByLabelText, getByTestId } = render(TableCalculateFooter, {
      target: table,
      props: {
        collection: col,
        listFields: col.fields,
        endpoint: '/api/v1/admin/content/invoices',
        bulkEnabled: false,
        hasStatus: true,
        filterParams: {},
      },
    });

    await fireEvent.change(getByLabelText('Calculate Code'), { target: { value: 'count' } });
    await waitFor(() => {
      expect(getByTestId('calc-result-code').textContent).toBe('—');
    });

    table.remove();
  });
});
