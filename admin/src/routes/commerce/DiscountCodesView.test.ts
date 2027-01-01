// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import DiscountCodesView from './DiscountCodesView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('DiscountCodesView', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
  });

  it('loads discount codes and renders popup settings', async () => {
    auth.user = { id: 'u1', email: 'admin@example.com', role: 'admin', active: true } as never;
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('discount-codes')) {
        return {
          data: [
            {
              id: 'dc1',
              code: 'WELCOME10',
              kind: 'percent',
              value: 10,
              min_subtotal_cents: 0,
              max_redemptions: 100,
              redeemed_count: 5,
              active: true,
              created_at: '2026-01-01T00:00:00Z',
              updated_at: '2026-01-01T00:00:00Z',
            },
          ],
        } as never;
      }
      return { data: [{ key: 'storefront.popup_code', value: 'WELCOME10' }] } as never;
    });

    render(DiscountCodesView);
    await waitFor(() => expect(screen.getByText('WELCOME10')).toBeTruthy());
  });

  it('handles empty state cleanly', async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [] } as never);
    render(DiscountCodesView);
    await waitFor(() => expect(document.body.textContent?.length).toBeGreaterThan(0));
  });
});
