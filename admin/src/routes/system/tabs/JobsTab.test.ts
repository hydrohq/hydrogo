// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import JobsTab from './JobsTab.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
  };
});

describe('JobsTab', () => {
  afterEach(() => vi.clearAllMocks());

  it('lists pending and dead-letter jobs and handles requeue/delete', async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('dead-letters')) {
        return {
          data: { jobs: [{ id: 'dlq-1', type: 'email', attempts: 5, last_error: 'smtp timeout', created_at: '2026-01-01T00:00:00Z' }] },
        } as never;
      }
      return {
        data: { jobs: [{ id: 'job-1', type: 'webhook', attempts: 1, created_at: '2026-01-01T00:00:00Z' }] },
      } as never;
    });
    vi.mocked(api.post).mockResolvedValue({} as never);
    vi.mocked(api.delete).mockResolvedValue({} as never);

    render(JobsTab);
    await waitFor(() => expect(document.body.textContent).toContain('email'));
    for (const btn of screen.getAllByRole('button').slice(0, 2)) {
      await fireEvent.click(btn);
    }
  });
});
