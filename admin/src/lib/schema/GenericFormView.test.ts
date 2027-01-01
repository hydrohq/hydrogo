// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { schema } from '$lib/stores/schema.svelte';
import GenericFormView from './GenericFormView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('GenericFormView', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
  });

  it('renders create and edit form states for a collection', async () => {
    auth.user = { id: 'u1', email: 'admin@example.com', role: 'admin', active: true } as never;
    schema.schema = {
      modules: {},
      resources: [
        {
          id: 'deals',
          label: 'Deals',
          source: 'content_type',
          fields: [
            { id: 'title', label: 'Title', kind: 'text', required: true },
            { id: 'notes', label: 'Notes', kind: 'textarea' },
            { id: 'amount', label: 'Amount', kind: 'number' },
            { id: 'active', label: 'Active', kind: 'boolean' },
          ],
        },
      ],
    } as never;
    vi.mocked(api.get).mockResolvedValue({
      data: { id: 'd1', title: 'Acme Deal', notes: 'Follow up', amount: 500, active: true },
    } as never);

    const r1 = render(GenericFormView, { props: { type: 'deals', id: 'new' } });
    await waitFor(() => expect(document.body.textContent).toContain('Title'));
    r1.unmount();

    render(GenericFormView, { props: { type: 'deals', id: 'd1' } });
    await waitFor(() => expect(api.get).toHaveBeenCalled());
  });
});
