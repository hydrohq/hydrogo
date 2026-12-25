// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { i18n } from '$lib/i18n/index.svelte';
import RecordCommsPanel from './RecordCommsPanel.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn() },
  };
});

describe('RecordCommsPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
  });

  it('renders masked communications and retries failed items', async () => {
    (api.get as any).mockResolvedValue({
      data: [
        {
          id: 'nob_1',
          channel: 'email',
          status: 'sent',
          recipient_masked: 'al***@example.com',
          subject: 'Invoice Ready',
          attempts: 1,
          timestamp: '2026-12-25T10:00:00Z',
          can_retry: false,
        },
        {
          id: 'nob_2',
          channel: 'sms',
          status: 'failed',
          recipient_masked: '***4567',
          last_error: 'gateway timeout',
          attempts: 3,
          timestamp: '2026-12-25T10:05:00Z',
          can_retry: true,
        },
      ],
    });
    (api.post as any).mockResolvedValue({ data: { id: 'nob_2', status: 'queued' } });

    render(RecordCommsPanel, {
      props: { endpoint: '/api/v1/admin/content/customers', recordId: 'c1' },
    });

    await waitFor(() => {
      expect(screen.getByText(/al\*\*\*@example\.com/)).toBeTruthy();
      expect(screen.getByText(/\*\*\*4567/)).toBeTruthy();
      expect(screen.getByText('gateway timeout')).toBeTruthy();
    });

    await fireEvent.click(screen.getByText('Retry'));
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/customers/c1/communications/nob_2/retry',
        {}
      );
    });
  });
});
