// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { i18n } from '$lib/i18n/index.svelte';
import MyWeekView from './MyWeekView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      get: vi.fn(),
      post: vi.fn(),
      patch: vi.fn(),
    },
  };
});

describe('MyWeekView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
    const yesterday = new Date(Date.now() - 86_400_000).toISOString();
    const tomorrow = new Date(Date.now() + 86_400_000).toISOString();
    (api.get as any).mockImplementation((url: string) => {
      if (url.includes('/my-tasks')) {
        return Promise.resolve({
          data: [
            {
              id: 't1',
              collection_id: 'deals',
              record_id: 'd1',
              author_actor: 'alice@test.local',
              body: 'Send revised quote',
              pinned: false,
              due_at: yesterday,
              created_at: yesterday,
              updated_at: yesterday,
            },
            {
              id: 't2',
              collection_id: 'deals',
              record_id: 'd2',
              author_actor: 'bob@test.local',
              body: 'Closed follow-up',
              pinned: false,
              due_at: tomorrow,
              completed_at: new Date().toISOString(),
              created_at: yesterday,
              updated_at: yesterday,
            },
          ],
          metadata: { overdue_count: 1, due_week_count: 0, completed_7d_count: 1 },
        });
      }
      return Promise.resolve({ data: { approvals: [] } });
    });
    (api.patch as any).mockResolvedValue({ data: { id: 't1' } });
  });

  it('renders KPIs, hides completed tasks by default, toggles completion, and reveals completed', async () => {
    render(MyWeekView);

    await waitFor(() => expect(screen.getByText('Send revised quote')).toBeTruthy());
    expect(screen.queryByText('Closed follow-up')).toBeNull();

    // Toggle show completed
    await fireEvent.click(screen.getByRole('checkbox', { name: /Show completed/ }));
    expect(screen.getByText('Closed follow-up')).toBeTruthy();

    // Toggle completion on open task
    const boxes = screen.getAllByLabelText('Toggle follow-up completion');
    await fireEvent.click(boxes[0]);
    await waitFor(() => {
      expect(api.patch).toHaveBeenCalledWith(
        '/api/v1/admin/content/deals/d1/notes/t1',
        { completed: true }
      );
    });
  });
});
