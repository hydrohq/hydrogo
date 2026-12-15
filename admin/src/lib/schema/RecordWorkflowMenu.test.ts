// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { schema } from '$lib/stores/schema.svelte';
import RecordWorkflowMenu from './RecordWorkflowMenu.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      ...actual.api,
      get: vi.fn(),
      post: vi.fn(),
    },
  };
});

describe('RecordWorkflowMenu', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    vi.mocked(api.post).mockReset();
    auth.user = { id: 'u1', email: 'ops@example.com', role: 'editor', active: true };
    auth.permissions = ['admin.operations.manage'];
    schema.schema = { modules: { workflows: true }, resources: [] } as any;
  });

  afterEach(() => {
    schema.schema = null as any;
    auth.user = null;
    auth.permissions = [];
  });

  it('hides when workflows module or operations permission is absent', () => {
    auth.permissions = ['admin.content.read'];
    const { queryByTestId } = render(RecordWorkflowMenu, {
      props: { collectionId: 'invoices', recordId: 'inv_1', recordData: { code: 'INV-1' } },
    });
    expect(queryByTestId('record-workflow-trigger')).toBeNull();
  });

  it('loads enabled workflows with manual first and triggers selected workflow with record payload', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        workflows: [
          { id: 'disabled-wf', name: 'Disabled', enabled: false, trigger: { manual: true }, steps: [] },
          { id: 'event-wf', name: 'Event Notify', enabled: true, trigger: { event: 'content.created' }, steps: [] },
          { id: 'send-pdf', name: 'Send PDF Receipt', enabled: true, trigger: { manual: true }, steps: [] },
        ],
      },
    });
    vi.mocked(api.post).mockResolvedValue({ data: { run: { id: 'run_1' } } });

    const onTriggered = vi.fn();
    const { getByTestId, container } = render(RecordWorkflowMenu, {
      props: {
        collectionId: 'invoices',
        recordId: 'inv_42',
        recordData: { code: 'INV-42', amount: '199.90' },
        onTriggered,
      },
    });

    await fireEvent.click(getByTestId('record-workflow-trigger'));

    await waitFor(() => {
      const items = Array.from(container.querySelectorAll('button[data-workflow-id]')) as HTMLButtonElement[];
      expect(items.map((el) => el.dataset.workflowId)).toEqual(['send-pdf', 'event-wf']);
    });

    const manualBtn = container.querySelector('button[data-workflow-id="send-pdf"]') as HTMLButtonElement;
    await fireEvent.click(manualBtn);

    await waitFor(() => {
      expect(vi.mocked(api.post)).toHaveBeenCalledWith(
        '/api/v1/admin/workflows/send-pdf/trigger',
        {
          collection: 'invoices',
          record_id: 'inv_42',
          record: { code: 'INV-42', amount: '199.90' },
        }
      );
      expect(onTriggered).toHaveBeenCalledOnce();
    });
  });
});
