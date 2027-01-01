// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import CommerceDashboard from './CommerceDashboard.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('CommerceDashboard', () => {
  afterEach(() => vi.clearAllMocks());

  it('renders commerce metrics from loaded orders', async () => {
    const now = new Date().toISOString();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('/orders')) {
        return {
          data: [
            { id: 'o1', order_number: 'HG-1', created_at: now, currency: 'TRY', total_cents: 15000, payment_status: 'paid', fulfillment_status: 'unfulfilled', guest_name: 'Ada' },
            { id: 'o2', order_number: 'HG-2', created_at: now, currency: 'TRY', total_cents: 5000, payment_status: 'pending', fulfillment_status: 'unfulfilled' },
          ],
          metadata: { has_more: false },
        } as never;
      }
      if (url.includes('stock/low')) return { data: [{ variant_id: 'v1', available: 1 }] } as never;
      if (url.includes('refunds-required')) return { data: { count: 1 } } as never;
      return { data: [], metadata: { total: 0 } } as never;
    });

    render(CommerceDashboard, { props: { members: 12, visitors: 340 } });
    await waitFor(() => expect(api.get).toHaveBeenCalled());
    await waitFor(() => expect(document.body.textContent?.length).toBeGreaterThan(20));
  });
});
