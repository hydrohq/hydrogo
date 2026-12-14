// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { schema } from '$lib/stores/schema.svelte';
import ApprovalsView from './ApprovalsView.svelte';

vi.mock('$lib/api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
  },
}));

describe('ApprovalsView', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
    schema.schema = null as any;
  });

  it('renders pending approvals with summary fields and approves with idempotency key', async () => {
    schema.schema = { modules: { workflows: true } } as any;
    auth.user = { id: 'u_mgr', role: 'admin', email: 'mgr@example.com' } as any;

    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        approvals: [
          {
            id: 'wfa_1',
            run_id: 'wfr_1',
            workflow_id: 'expense_approval',
            step_index: 0,
            step_id: 'manager_gate',
            title: 'Approve Expense EXP-100',
            summary: { amount: '950.00', currency: 'TRY' },
            min_approvals: 1,
            approved_count: 0,
            status: 'pending',
            require_comment_on_reject: true,
            version: 1,
            created_at: '2026-12-14T10:00:00Z',
            updated_at: '2026-12-14T10:00:00Z',
            can_decide: true,
          },
        ],
      },
    } as any);
    vi.mocked(api.post).mockResolvedValueOnce({ data: {} } as any);
    vi.mocked(api.get).mockResolvedValueOnce({ data: { approvals: [] } } as any);

    render(ApprovalsView);

    expect(await screen.findByText('Approve Expense EXP-100')).toBeTruthy();
    expect(screen.getByText('950.00')).toBeTruthy();

    await fireEvent.click(screen.getByText('Approve'));
    await fireEvent.click(screen.getByText('Approve', { selector: 'button[type="submit"]' }));

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/approvals/wfa_1/approve',
        { comment: '', version: 1 },
        expect.objectContaining({
          headers: expect.objectContaining({ 'Idempotency-Key': expect.any(String) }),
        }),
      );
    });
  });

  it('requires a reason before rejecting and surfaces server request_id errors', async () => {
    schema.schema = { modules: { workflows: true } } as any;
    auth.user = { id: 'u_ed', role: 'editor', email: 'ed@example.com' } as any;

    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        approvals: [
          {
            id: 'wfa_2',
            run_id: 'wfr_2',
            workflow_id: 'refund_approval',
            step_index: 0,
            step_id: 'editor_gate',
            title: 'Approve Refund R-22',
            min_approvals: 1,
            approved_count: 0,
            status: 'pending',
            require_comment_on_reject: true,
            version: 2,
            created_at: '2026-12-14T10:00:00Z',
            updated_at: '2026-12-14T10:00:00Z',
            can_decide: true,
          },
        ],
      },
    } as any);

    render(ApprovalsView);
    expect(await screen.findByText('Approve Refund R-22')).toBeTruthy();

    await fireEvent.click(screen.getByText('Reject'));
    await fireEvent.click(screen.getByText('Reject', { selector: 'button[type="submit"]' }));
    expect(screen.getByText('A reason is required to reject this request.')).toBeTruthy();
    expect(api.post).not.toHaveBeenCalled();

    const textarea = screen.getByLabelText(/Comment \/ Reason/i);
    await fireEvent.input(textarea, { target: { value: 'Missing receipt' } });
    vi.mocked(api.post).mockRejectedValueOnce({
      message: 'workflow approval version conflict',
      requestId: 'req_409',
    });

    await fireEvent.click(screen.getByText('Reject', { selector: 'button[type="submit"]' }));
    expect(await screen.findByText('workflow approval version conflict')).toBeTruthy();
    expect(screen.getByText('Request ID: req_409')).toBeTruthy();
  });
});
