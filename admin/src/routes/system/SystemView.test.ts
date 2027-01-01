// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import SystemView from './SystemView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('SystemView', () => {
  afterEach(() => vi.clearAllMocks());

  it('renders system overview and exercises tabs', async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('/system/info')) {
        return {
          data: {
            version: '0.24.1',
            go_version: 'go1.27.5',
            dialect: 'sqlite',
            capacity_profile: 'compact',
            dev_mode: false,
            safe_mode: false,
            modules: { pages: true, commerce: true },
          },
        } as never;
      }
      if (url.includes('/health')) {
        return { data: { ok: true, checked_at: '2026-01-01T00:00:00Z' } } as never;
      }
      if (url.includes('/jobs')) {
        return { data: { items: [], stats: { Depth: 0, DeadLetters: 0 } } } as never;
      }
      if (url.includes('/services')) {
        return { data: [] } as never;
      }
      return { data: {} } as never;
    });

    render(SystemView);
    await waitFor(() => expect(document.body.textContent).toContain('0.24.1'));
    for (const btn of screen.getAllByRole('button').slice(0, 6)) {
      await fireEvent.click(btn);
    }
  });
});
