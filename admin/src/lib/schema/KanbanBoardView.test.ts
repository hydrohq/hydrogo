// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { api, ApiClientError } from '$lib/api/client';
import type { Collection } from '$lib/api/types';
import KanbanBoardView from './KanbanBoardView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      ...actual.api,
      post: vi.fn(),
      put: vi.fn(),
    },
  };
});

const ticketsCollection: Collection = {
  id: 'tickets',
  label: 'Tickets',
  title_field: 'subject',
  state_machine: {
    field: 'status',
    initial: 'open',
    transitions: [{ from: 'open', to: 'doing' }],
  },
  views: {
    kanban: {
      id: 'board',
      label: 'Board',
      field: 'status',
      title_field: 'subject',
      card_fields: ['owner'],
      columns: ['open', 'doing', 'done'],
    },
  },
  fields: [
    { id: 'subject', label: 'Subject', kind: 'text' },
    { id: 'status', label: 'Status', kind: 'select', options: ['open', 'doing', 'done'] },
    { id: 'owner', label: 'Owner', kind: 'text' },
  ],
};

describe('KanbanBoardView', () => {
  beforeEach(() => {
    vi.mocked(api.post).mockReset();
    vi.mocked(api.put).mockReset();
  });

  it('calls POST /state with version on card move and calls onMoved', async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { id: 't1', status: 'doing', version: 2 } });
    const onMoved = vi.fn();

    const { container } = render(KanbanBoardView, {
      props: {
        collection: ticketsCollection,
        endpoint: '/api/v1/admin/content/tickets',
        items: [{ id: 't1', subject: 'Bug report', status: 'open', owner: 'ada', version: 1 }],
        onOpenRecord: vi.fn(),
        onMoved,
      },
    });

    const select = container.querySelector('[data-kanban-card="t1"] select') as HTMLSelectElement;
    await fireEvent.change(select, { target: { value: 'doing' } });

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/tickets/t1/state',
        { to: 'doing', version: 1 },
        { headers: expect.objectContaining({ 'Idempotency-Key': expect.any(String) }) }
      );
      expect(onMoved).toHaveBeenCalled();
    });
  });

  it('sends Idempotency-Key on a PUT move for a type without a state machine', async () => {
    const plainCollection: Collection = {
      ...ticketsCollection,
      state_machine: undefined,
      views: {
        kanban: {
          id: 'board',
          label: 'Board',
          field: 'status',
          title_field: 'subject',
          columns: ['open', 'active', 'done'],
        },
      },
    };
    vi.mocked(api.put).mockResolvedValue({ data: { id: 'p1', status: 'active', version: 2 } });
    const onMoved = vi.fn();
    const { container } = render(KanbanBoardView, {
      props: {
        collection: plainCollection,
        endpoint: '/api/v1/admin/content/projects',
        items: [{ id: 'p1', subject: 'Brand refresh', status: 'open', version: 1 }],
        onOpenRecord: vi.fn(),
        onMoved,
      },
    });
    const select = container.querySelector('[data-kanban-card="p1"] select') as HTMLSelectElement;
    await fireEvent.change(select, { target: { value: 'active' } });
    await waitFor(() => {
      expect(api.put).toHaveBeenCalledWith(
        '/api/v1/admin/content/projects/p1',
        { status: 'active', version: 1 },
        { headers: expect.objectContaining({ 'Idempotency-Key': expect.any(String) }) }
      );
      expect(onMoved).toHaveBeenCalled();
    });
  });

  it('reverts the card to its original column and shows request_id on transition error', async () => {
    vi.mocked(api.post).mockRejectedValue(
      new ApiClientError({ code: 'forbidden', message: 'transition denied', request_id: 'req-kanban-403' }, 403)
    );

    const { container } = render(KanbanBoardView, {
      props: {
        collection: ticketsCollection,
        endpoint: '/api/v1/admin/content/tickets',
        items: [{ id: 't1', subject: 'Bug report', status: 'open', version: 1 }],
        onOpenRecord: vi.fn(),
      },
    });

    const select = container.querySelector('[data-kanban-card="t1"] select') as HTMLSelectElement;
    await fireEvent.change(select, { target: { value: 'done' } });

    await waitFor(() => {
      const errBanner = container.querySelector('[data-kanban-error="true"]');
      expect(errBanner?.textContent).toContain('transition denied');
      expect(errBanner?.textContent).toContain('req-kanban-403');
    });

    const openCol = container.querySelector('[data-kanban-column="open"]');
    expect(openCol?.querySelector('[data-kanban-card="t1"]')).toBeTruthy();
  });
});
