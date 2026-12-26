// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';
import MarketingTab from './MarketingTab.svelte';
import { api } from '$lib/api/client';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      get: vi.fn(),
      put: vi.fn(),
      post: vi.fn(),
    },
  };
});

describe('MarketingTab', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders live feed URLs and module hint when CAPI addon is unavailable', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        available: false,
        enabled: false,
        catalog_feed_url: 'https://shop.example/feeds/meta-catalog.xml',
        google_feed_url: 'https://shop.example/google-shopping.xml',
      },
    });
    const { findByText } = render(MarketingTab);
    expect(await findByText('https://shop.example/feeds/meta-catalog.xml')).toBeTruthy();
    expect(await findByText('https://shop.example/google-shopping.xml')).toBeTruthy();
    expect(await findByText(/hydro-modules/i)).toBeTruthy();
  });

  it('saves Pixel ID & test code and sends a test event when CAPI is available', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        available: true,
        enabled: true,
        pixel_id: '1234567890',
        has_access_token: true,
        access_token_hint: '••••abcd',
        test_event_code: 'TEST123',
        catalog_feed_url: 'https://shop.example/feeds/meta-catalog.xml',
        google_feed_url: 'https://shop.example/google-shopping.xml',
        outbox_pending: 2,
      },
    });
    vi.mocked(api.put).mockResolvedValue({
      data: {
        available: true,
        enabled: true,
        pixel_id: '9876543210',
        has_access_token: true,
        access_token_hint: '••••abcd',
        test_event_code: 'TEST999',
        catalog_feed_url: 'https://shop.example/feeds/meta-catalog.xml',
        google_feed_url: 'https://shop.example/google-shopping.xml',
        outbox_pending: 2,
      },
    });
    vi.mocked(api.post).mockResolvedValue({
      data: { events_received: 1, fbtrace_id: 'TRACE-XYZ' },
    });

    const { findByLabelText, getByRole, findByText } = render(MarketingTab);
    const pixelInput = (await findByLabelText(/Pixel ID/i)) as HTMLInputElement;
    await fireEvent.input(pixelInput, { target: { value: '9876543210' } });

    const testInput = (await findByLabelText(/Test Event Code/i)) as HTMLInputElement;
    await fireEvent.input(testInput, { target: { value: 'TEST999' } });

    await fireEvent.click(getByRole('button', { name: /Save Meta Settings/i }));
    await waitFor(() => {
      expect(api.put).toHaveBeenCalledWith('/api/v1/admin/commerce/marketing/meta', {
        enabled: true,
        pixel_id: '9876543210',
        access_token: '',
        test_event_code: 'TEST999',
      });
    });

    await fireEvent.click(getByRole('button', { name: /Send Test Event/i }));
    expect(await findByText(/TRACE-XYZ/)).toBeTruthy();
  });
});
