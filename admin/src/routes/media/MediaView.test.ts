// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import MediaView from './MediaView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('MediaView', () => {
  afterEach(() => vi.clearAllMocks());

  it('loads folders and assets and opens asset detail modal', async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('/folders')) {
        return { data: [{ id: 'f1', name: 'Banners' }] } as never;
      }
      return {
        data: [
          {
            id: 'm1',
            original_filename: 'hero.png',
            mime_type: 'image/png',
            size_bytes: 2048,
            url: '/media/hero.png',
            folder_id: 'f1',
            visibility: 'public',
          },
        ],
      } as never;
    });

    render(MediaView);
    await waitFor(() => expect(screen.getByText('hero.png')).toBeTruthy());
    expect(document.body.textContent).toContain('hero.png');

    await fireEvent.click(screen.getByText('hero.png'));
    await waitFor(() => expect(screen.getByRole('dialog')).toBeTruthy());
  });
});
