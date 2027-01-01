// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import PageEditorView from './PageEditorView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('PageEditorView', () => {
  afterEach(() => vi.clearAllMocks());

  it('renders new page editor and loads existing page', async () => {
    const r1 = render(PageEditorView, { props: { id: 'new' } });
    await waitFor(() => expect(document.body.textContent?.length).toBeGreaterThan(10));
    r1.unmount();

    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        id: 'p1',
        title: 'About Us',
        slug: 'about',
        locale: 'en',
        body: '<p>Hello</p>',
        blocks: [{ id: 'b1', type: 'rich_text', data: { html: '<p>Hi</p>' } }],
        status: 'draft',
        version: 1,
      },
    } as never);
    render(PageEditorView, { props: { id: 'p1' } });
    await waitFor(() => expect(api.get).toHaveBeenCalled());
  });
});
