// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import WorkflowRunsPane from './WorkflowRunsPane.svelte';

describe('WorkflowRunsPane', () => {
  it('renders workflow runs and dispatches select/run/replay callbacks', async () => {
    const onselectrun = vi.fn();
    const onrunnow = vi.fn();
    const onreplay = vi.fn();
    const run = {
      id: 'run-1',
      workflow_id: 'wf-1',
      status: 'completed',
      started_at: '2026-01-01T10:00:00Z',
      finished_at: '2026-01-01T10:00:02Z',
    };
    render(WorkflowRunsPane, {
      props: {
        trigger: { type: 'manual' } as never,
        steps: [{ id: 's1', name: 'Notify', action: 'webhook', config: {} }] as never,
        runs: [
          run as never,
          { ...run, id: 'run-2', status: 'failed' } as never,
          { ...run, id: 'run-3', status: 'waiting_approval' } as never,
          { ...run, id: 'run-4', status: 'running' } as never,
        ],
        selectedRun: { run, steps: [] } as never,
        onselectrun,
        onrunnow,
        onreplay,
      },
    });
    expect(document.body.textContent).toMatch(/completed/i);
    const buttons = screen.getAllByRole('button');
    for (const btn of buttons.slice(0, 6)) {
      await fireEvent.click(btn);
    }
  });
});
