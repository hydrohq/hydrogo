// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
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
      { id: 'amount', label: 'Amount', kind: 'number', decimals: 2, visible_in_list: true } as any,
      { id: 'secret', label: 'Secret', kind: 'number', private: true, visible_in_list: true },
    ],
  };
}

describe('TableCalculateFooter', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    auth.user = { id: 'u1', email: 'reader@example.com', role: 'editor', active: true };
    auth.permissions = ['admin.content.read'];
  });

  it('offers numeric metrics only on numeric columns and renders exact decimal sums via popover', async () => {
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

    // Private fields omit selector
    expect(queryByLabelText('Calculate Secret')).toBeNull();

    // Text column only shows Count option (portaled directly to document.body)
    await fireEvent.click(getByLabelText('Calculate Code'));
    const countItem = screen.getByRole('menuitemradio', { name: 'Count' });
    expect(countItem.closest('[data-calc-popover]')?.parentElement).toBe(document.body);
    expect(screen.queryByRole('menuitemradio', { name: 'Sum' })).toBeNull();

    // Switch to numeric column popover -> offers Count, Sum, Average, Min, Max
    await fireEvent.click(getByLabelText('Calculate Amount'));
    expect(screen.getByRole('menuitemradio', { name: 'Sum' })).toBeTruthy();
    expect(screen.getByRole('menuitemradio', { name: 'Average' })).toBeTruthy();

    await fireEvent.click(screen.getByRole('menuitemradio', { name: 'Sum' }));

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
    await fireEvent.click(getByLabelText('Calculate Amount'));
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Clear' }));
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

    await fireEvent.click(getByLabelText('Calculate Code'));
    await fireEvent.click(screen.getByRole('menuitemradio', { name: 'Count' }));
    await waitFor(() => {
      expect(getByTestId('calc-result-code').textContent).toBe('—');
    });

    table.remove();
  });
});
