// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import CommerceOrdersView from './CommerceOrdersView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('CommerceOrdersView', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
  });

  it('lists orders and opens order detail modal', async () => {
    auth.user = { id: 'u1', email: 'admin@example.com', role: 'admin', active: true } as never;
    const sampleOrder = {
      id: 'ord-1',
      order_number: 'HG-2001',
      guest_name: 'Ada Lovelace',
      guest_email: 'ada@example.com',
      currency: 'TRY',
      subtotal_cents: 10000,
      discount_cents: 0,
      tax_cents: 1800,
      shipping_cents: 0,
      total_cents: 11800,
      payment_status: 'paid',
      fulfillment_status: 'unfulfilled',
      created_at: '2026-01-01T10:00:00Z',
    };
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.endsWith('/ord-1')) {
        return { data: { order: sampleOrder, items: [], events: [] } } as never;
      }
      if (url.includes('refunds-required')) {
        return { data: { count: 0, items: [] } } as never;
      }
      if (url.includes('shipping/carriers')) {
        return { data: [] } as never;
      }
      if (url.includes('invoicing')) {
        return { data: { enabled: false } } as never;
      }
      return { data: [sampleOrder] } as never;
    });

    render(CommerceOrdersView);
    await waitFor(() => expect(screen.getByText('HG-2001')).toBeTruthy());
    await fireEvent.click(screen.getByText('HG-2001'));
    await waitFor(() => expect(screen.getByRole('dialog')).toBeTruthy());
  });
});
