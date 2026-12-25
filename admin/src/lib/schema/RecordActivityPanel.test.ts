// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { confirmAction } from '$lib/confirm';
import { i18n } from '$lib/i18n/index.svelte';
import RecordActivityPanel from './RecordActivityPanel.svelte';

vi.mock('$lib/confirm', () => ({
  confirmAction: vi.fn(async () => true),
}));

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      get: vi.fn(),
      post: vi.fn(),
      patch: vi.fn(),
      delete: vi.fn(),
    },
  };
});

describe('RecordActivityPanel', () => {
  const nowIso = new Date().toISOString();

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(confirmAction).mockResolvedValue(true);
    i18n.locale = 'en';
    (api.get as any).mockImplementation((url: string) => {
      if (url.endsWith('/communications')) {
        return Promise.resolve({
          data: [
            {
              id: 'comm_1',
              channel: 'email',
              status: 'sent',
              recipient_masked: 'a***@test.local',
              subject: 'Renewal Quote',
              attempts: 1,
              timestamp: nowIso,
              can_retry: false,
            },
          ],
        });
      }
      if (url.endsWith('/notes')) {
        return Promise.resolve({
          data: [
            {
              id: 'note_1',
              collection_id: 'deals',
              record_id: 'd1',
              author_actor: 'alice@test.local',
              body: 'Call @bob@test.local tomorrow',
              mentions: ['bob@test.local'],
              pinned: true,
              assignee_id: 'bob@test.local',
              due_at: '2026-12-30T00:00:00Z',
              created_at: nowIso,
              updated_at: nowIso,
            },
          ],
        });
      }
      return Promise.resolve({
        data: [
          {
            kind: 'revision',
            id: 'rev_1',
            action: 'updated',
            actor: 'alice@test.local',
            at: nowIso,
            version: 2,
          },
        ],
        metadata: { has_more: false },
      });
    });
  });

  it('switches between All, Notes, History, and Comms tabs and creates/toggles notes', async () => {
    (api.post as any).mockResolvedValue({ data: { id: 'note_2' } });
    (api.patch as any).mockResolvedValue({ data: { id: 'note_1' } });
    (api.delete as any).mockResolvedValue({});

    render(RecordActivityPanel, {
      props: { endpoint: '/api/v1/admin/content/deals', recordId: 'd1' },
    });

    await waitFor(() => {
      expect(screen.getByText('Call @bob@test.local tomorrow')).toBeTruthy();
      expect(screen.getByText('updated')).toBeTruthy();
      expect(screen.getByText(/a\*\*\*@test\.local/)).toBeTruthy();
    });

    // Switch to Notes tab and post a new note
    await fireEvent.click(screen.getByRole('tab', { name: /Notes/ }));
    const box = screen.getByLabelText(/Write an internal note/);
    await fireEvent.input(box, { target: { value: 'Follow up with finance' } });
    await fireEvent.click(screen.getByText('Post note'));

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/deals/d1/notes',
        expect.objectContaining({ body: 'Follow up with finance' })
      );
    });

    // Toggle task completion checkbox
    const checkbox = screen.getByLabelText('Toggle follow-up completion');
    await fireEvent.click(checkbox);
    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/api/v1/admin/content/deals/d1/notes/note_1',
        { completed: true }
      );
    });

    // Delete note (cancel first, then confirm)
    vi.mocked(confirmAction).mockResolvedValueOnce(false);
    await fireEvent.click(screen.getByText('Delete'));
    expect(api.delete).not.toHaveBeenCalled();

    await fireEvent.click(screen.getByText('Delete'));
    await waitFor(() => {
      expect(confirmAction).toHaveBeenCalledTimes(2);
      expect(api.delete).toHaveBeenCalledWith('/api/v1/admin/content/deals/d1/notes/note_1');
    });

    // Switch to History tab
    await fireEvent.click(screen.getByRole('tab', { name: 'History' }));
    expect(screen.getByText('updated')).toBeTruthy();

    // Switch to Comms tab
    await fireEvent.click(screen.getByRole('tab', { name: /Comms/ }));
    await waitFor(() => expect(screen.getByText(/a\*\*\*@test\.local/)).toBeTruthy());
  });

  it('collapses date groups and resets filters when no entries match', async () => {
    render(RecordActivityPanel, {
      props: { endpoint: '/api/v1/admin/content/deals', recordId: 'd1' },
    });

    await waitFor(() => expect(screen.getByText('updated')).toBeTruthy());

    // Collapse the Today group
    const groupBtn = screen.getByRole('button', { name: /Today/ });
    expect(groupBtn.getAttribute('aria-expanded')).toBe('true');
    await fireEvent.click(groupBtn);
    expect(groupBtn.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByText('updated')).toBeNull();
    await fireEvent.click(groupBtn);
    expect(screen.getByText('updated')).toBeTruthy();

    // Filter to Changes then re-click All
    await fireEvent.click(screen.getByRole('button', { name: /Changes/ }));
    expect(screen.queryByText(/a\*\*\*@test\.local/)).toBeNull();
    expect(screen.getByText('updated')).toBeTruthy();
  });

  it('pages past the first twenty entries using the metadata envelope', async () => {
    const first = Array.from({ length: 20 }, (_, i) => ({
      kind: 'audit',
      id: `aud-${i}`,
      action: 'content.update',
      at: '2026-12-13T09:00:00Z',
    }));
    const second = [{ kind: 'audit', id: 'aud-20', action: 'content.create', at: '2026-12-13T08:00:00Z' }];

    (api.get as any).mockImplementation((url: string, options?: { params?: Record<string, unknown> }) => {
      if (url.endsWith('/communications') || url.endsWith('/notes')) {
        return Promise.resolve({ data: [] });
      }
      const offset = Number(options?.params?.offset ?? 0);
      return Promise.resolve({
        data: offset === 0 ? first : second,
        metadata: { has_more: offset === 0 },
      });
    });

    render(RecordActivityPanel, {
      props: { endpoint: '/api/v1/admin/content/invoices', recordId: 'inv-1' },
    });

    await waitFor(() => expect(screen.getAllByText('content.update')).toHaveLength(20));
    const more = screen.getByRole('button', { name: 'Load more' });
    await fireEvent.click(more);

    await waitFor(() => expect(screen.getByText('content.create')).toBeTruthy());
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull();
    const offsets = (api.get as any).mock.calls
      .filter((call: any[]) => String(call[0]).endsWith('/activity'))
      .map((call: any[]) => call[1]?.params?.offset);
    expect(offsets).toEqual([0, 20]);
  });
});
