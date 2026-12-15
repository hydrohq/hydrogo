// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api, ApiClientError } from '$lib/api/client';
import WorkflowsView from './WorkflowsView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  };
});

function sampleDefinition(over: Partial<any> = {}) {
  return {
    id: 'welcome-email',
    name: 'Welcome Email',
    enabled: true,
    trigger: { event: 'member.registered', manual: true },
    steps: [{ id: 's1', action: 'delay', duration: '5m' }],
    ...over,
  };
}

function sampleRun(over: Partial<any> = {}) {
  return {
    id: 'wfr_100',
    workflow_id: 'welcome-email',
    trigger_topic: 'member.registered',
    status: 'completed',
    payload_json: '{"email":"ada@example.com"}',
    state_json: '{}',
    current_step_index: 1,
    current_step_id: '',
    attempts: 0,
    next_run_at: '2026-12-11T10:00:00Z',
    created_at: '2026-12-11T10:00:00Z',
    updated_at: '2026-12-11T10:01:00Z',
    ...over,
  };
}

describe('WorkflowsView', () => {
  afterEach(() => {
    vi.mocked(api.get).mockReset();
    vi.mocked(api.post).mockReset();
    vi.mocked(api.put).mockReset();
    vi.mocked(api.delete).mockReset();
  });

  it('renders loaded workflow definitions and execution runs', async () => {
    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === '/api/v1/admin/workflows') {
        return Promise.resolve({ data: { workflows: [sampleDefinition()] } });
      }
      if (url.startsWith('/api/v1/admin/workflows/runs')) {
        return Promise.resolve({ data: { runs: [sampleRun()] } });
      }
      return Promise.resolve({ data: {} });
    });

    render(WorkflowsView, { props: {} });

    await waitFor(() => {
      expect(screen.getByText('Welcome Email')).toBeTruthy();
      expect(screen.getByText('wfr_100')).toBeTruthy();
    });
  });

  it('shows empty states when no definitions or runs exist', async () => {
    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === '/api/v1/admin/workflows') {
        return Promise.resolve({ data: { workflows: [] } });
      }
      return Promise.resolve({ data: { runs: [] } });
    });

    render(WorkflowsView, { props: {} });

    await waitFor(() => {
      expect(screen.getByText('No workflow YAML definitions loaded.')).toBeTruthy();
      expect(screen.getByText('No workflow runs match the current filters.')).toBeTruthy();
    });
  });

  it('opens run inspector and triggers manual run and failed run replay', async () => {
    const failedRun = sampleRun({ id: 'wfr_fail', status: 'failed', current_step_id: 's1', last_error: 'boom', attempts: 2 });
    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === '/api/v1/admin/workflows') {
        return Promise.resolve({ data: { workflows: [sampleDefinition()] } });
      }
      if (url === '/api/v1/admin/workflows/runs/wfr_fail') {
        return Promise.resolve({
          data: {
            run: failedRun,
            steps: [
              {
                id: 'wfs_1',
                run_id: 'wfr_fail',
                step_index: 0,
                step_id: 'vip_bonus',
                action: 'mail.send',
                status: 'skipped',
                attempt: 0,
                output_json: '{"skipped":true}',
                started_at: '2026-12-11T10:00:00Z',
              },
              {
                id: 'wfs_2',
                run_id: 'wfr_fail',
                step_index: 1,
                step_id: 's1',
                action: 'go.handler',
                status: 'failed',
                attempt: 2,
                output_json: '{}',
                last_error: 'boom',
                started_at: '2026-12-11T10:00:00Z',
              },
            ],
          },
        });
      }
      return Promise.resolve({ data: { runs: [failedRun] } });
    });
    vi.mocked(api.post).mockResolvedValue({ data: { run: failedRun } });

    render(WorkflowsView, { props: {} });
    await waitFor(() => expect(screen.getByText('wfr_fail')).toBeTruthy());

    await fireEvent.click(screen.getByText('Inspect'));
    await waitFor(() => {
      expect(screen.getByText('go.handler')).toBeTruthy();
      expect(screen.getByText('Skipped')).toBeTruthy();
    });
    await fireEvent.click(screen.getByText('Close'));

    await fireEvent.click(screen.getByText('Replay'));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/v1/admin/workflows/runs/wfr_fail/replay', {}));

    await fireEvent.click(screen.getByText('Trigger Run'));
    await fireEvent.click(screen.getByText('Start Run'));
    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/api/v1/admin/workflows/welcome-email/trigger', {}));
  });

  it('renders API error banner with request_id when load fails', async () => {
    vi.mocked(api.get).mockRejectedValue(
      new ApiClientError({ code: 'INTERNAL_ERROR', message: 'Backend down', request_id: 'req_wf_999' }, 500),
    );

    render(WorkflowsView, { props: {} });

    await waitFor(() => {
      expect(screen.getByRole('alert')).toBeTruthy();
      expect(screen.getByText('Backend down')).toBeTruthy();
      expect(screen.getByText(/req_wf_999/)).toBeTruthy();
    });
  });

  it('opens Visual Workflow Editor, detects issues, and saves + publishes draft', async () => {
    const initialDetail = {
      workflow: sampleDefinition({
        id: 'lead_flow',
        name: 'Lead Flow',
        read_only: false,
        source: 'db',
        enabled: false,
        draft_version: 1,
        published_version: 0,
        steps: [{ id: 'step_mail', action: 'mail.send', to: '', subject: '' }],
      }),
      draft: sampleDefinition({
        id: 'lead_flow',
        name: 'Lead Flow',
        trigger: { manual: true },
        steps: [{ id: 'step_mail', action: 'mail.send', to: '', subject: '' }],
      }),
      published: null,
      versions: [],
      issues: [],
      yaml: 'id: lead_flow',
      has_unpublished_changes: true,
    };

    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === '/api/v1/admin/workflows/lead_flow') {
        return Promise.resolve({ data: initialDetail });
      }
      if (url.startsWith('/api/v1/admin/workflows/runs')) {
        return Promise.resolve({ data: { runs: [] } });
      }
      return Promise.resolve({ data: {} });
    });
    vi.mocked(api.put).mockResolvedValue({
      data: {
        ...initialDetail,
        workflow: { ...initialDetail.workflow, draft_version: 2 },
        draft: {
          ...initialDetail.draft,
          steps: [{ id: 'step_mail', action: 'mail.send', to: 'ops@example.com', subject: 'Fixed' }],
        },
      },
    });
    vi.mocked(api.post).mockResolvedValue({
      data: {
        ...initialDetail,
        workflow: { ...initialDetail.workflow, enabled: true, draft_version: 2, published_version: 1 },
        has_unpublished_changes: false,
      },
    });

    render(WorkflowsView, { props: { workflowId: 'lead_flow' } });

    await waitFor(() => {
      expect(screen.getAllByText('2 to fix').length).toBeGreaterThanOrEqual(1);
    });

    // Click node to configure missing To & Subject fields
    const nodeBtn = document.querySelector('[data-node-card="step_mail"]') as HTMLElement;
    expect(nodeBtn).toBeTruthy();
    await fireEvent.click(nodeBtn);
    const toInput = screen.getByLabelText('To') as HTMLInputElement;
    const subjInput = screen.getByLabelText('Subject') as HTMLInputElement;
    await fireEvent.input(toInput, { target: { value: 'ops@example.com' } });
    await fireEvent.input(subjInput, { target: { value: 'Fixed' } });

    await waitFor(() => {
      expect(screen.queryByText('2 to fix')).toBeNull();
    });

    await fireEvent.click(screen.getByText('Publish changes'));
    await waitFor(() => {
      expect(api.put).toHaveBeenCalled();
      expect(api.post).toHaveBeenCalledWith('/api/v1/admin/workflows/lead_flow/publish', { expected_version: 2 });
    });
  });
});
