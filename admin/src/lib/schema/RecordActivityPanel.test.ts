// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { i18n } from '$lib/i18n/index.svelte';
import RecordActivityPanel from './RecordActivityPanel.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn() },
  };
});

describe('RecordActivityPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
  });

  it('renders activity entries with diffs and loads additional pages', async () => {
    (api.get as any)
      .mockResolvedValueOnce({
        data: [
          {
            kind: 'revision',
            id: 'rev-2',
            action: 'updated',
            actor: 'alice@example.com',
            at: '2026-12-13T10:00:00Z',
            version: 2,
            changes: [{ field: 'status', label: 'Status', from: 'draft', to: 'approved' }],
          },
        ],
        meta: { has_more: true },
      })
      .mockResolvedValueOnce({
        data: [
          {
            kind: 'audit',
            id: 'aud-1',
            action: 'content.create',
            actor: 'alice@example.com',
            at: '2026-12-13T09:00:00Z',
            version: 1,
          },
        ],
        meta: { has_more: false },
      });

    render(RecordActivityPanel, {
      props: { endpoint: '/api/v1/admin/content/invoices', recordId: 'inv-1' },
    });

    await waitFor(() => {
      expect(screen.getByText('updated')).toBeTruthy();
      expect(screen.getByText('Status:')).toBeTruthy();
      expect(screen.getByText('approved')).toBeTruthy();
    });

    await fireEvent.click(screen.getByText('Load more'));
    await waitFor(() => {
      expect(screen.getByText('content.create')).toBeTruthy();
    });
    expect(screen.queryByText('Load more')).toBeNull();
  });
});
