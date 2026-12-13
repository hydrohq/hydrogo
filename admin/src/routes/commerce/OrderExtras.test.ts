// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const { get } = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('$lib/api/client', () => ({
  api: { get, post: vi.fn() },
  ApiClientError: class ApiClientError extends Error {
    status = 404;
  },
}));
vi.mock('$lib/confirm', () => ({ confirmAction: vi.fn() }));

import OrderExtras from './OrderExtras.svelte';

function makeOrder(name: string) {
  return {
    id: 'order_1',
    order_number: 'HQ-1001',
    created_at: '2026-01-05T10:00:00Z',
    payment_status: 'paid',
    fulfillment_status: 'unfulfilled',
    guest_name: name,
    guest_address: 'Main Street 1',
    guest_city: 'Istanbul',
    guest_postal_code: '34000',
    guest_country: 'TR',
    guest_phone: '+90 555 000 00 00',
    items: [{ sku: 'SKU-1', title: 'Coffee beans', quantity: 2 }]
  };
}

describe('OrderExtras print sheet', () => {
  beforeEach(() => {
    get.mockReset().mockResolvedValue({ data: [] });
    document.body.innerHTML = '';
  });

  it('renders the customer name as text, never as markup', async () => {
    const printDoc = document.implementation.createHTMLDocument('print');
    const printWindow = {
      document: printDoc,
      focus: vi.fn(),
      print: vi.fn()
    };
    const open = vi.spyOn(window, 'open').mockReturnValue(printWindow as unknown as Window);

    render(OrderExtras, {
      props: { order: makeOrder('<img src=x onerror="window.__xss=1">'), canWrite: false, onchanged: () => {} }
    });

    await fireEvent.click(screen.getByText('Print packing slip'));

    expect(open).toHaveBeenCalled();
    expect(printDoc.querySelector('img')).toBeNull();
    expect(printDoc.querySelector('script')).toBeNull();
    expect(printDoc.body.textContent).toContain('<img src=x onerror="window.__xss=1">');
    expect(printDoc.body.textContent).toContain('Coffee beans');
    open.mockRestore();
  });
});
