// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import LedgerView from './LedgerView.svelte';

vi.mock('$lib/api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
  },
}));

describe('LedgerView', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
  });

  it('loads accounts, switches to statement, and reverses a journal entry', async () => {
    auth.user = { id: 'u_admin', role: 'admin', email: 'admin@example.com' } as any;

    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        accounts: [
          {
            id: 'lacc_cash',
            code: '100.01',
            name: 'Main Cash',
            type: 'asset',
            currency: 'TRY',
            active: true,
            created_at: '2026-12-14T10:00:00Z',
            updated_at: '2026-12-14T10:00:00Z',
            debit_total_minor: 150000,
            credit_total_minor: 0,
            balance_minor: 150000,
          },
        ],
      },
    } as any);

    render(LedgerView);

    expect(await screen.findByText('Main Cash')).toBeTruthy();
    expect(screen.getAllByText('1,500.00 TRY').length).toBeGreaterThanOrEqual(2);

    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        account: {
          id: 'lacc_cash',
          code: '100.01',
          name: 'Main Cash',
          type: 'asset',
          currency: 'TRY',
          active: true,
          created_at: '2026-12-14T10:00:00Z',
          updated_at: '2026-12-14T10:00:00Z',
        },
        opening_balance_minor: 0,
        entries: [
          {
            line_id: 'llin_1',
            journal_id: 'ljrn_1',
            posted_at: '2026-12-14T10:00:00Z',
            reference_type: 'invoice',
            reference_id: 'inv_1',
            journal_memo: 'Invoice payment',
            debit_minor: 150000,
            credit_minor: 0,
            balance_after_minor: 150000,
          },
        ],
        total_count: 1,
        limit: 50,
        offset: 0,
        has_more: false,
      },
    } as any);

    await fireEvent.click(screen.getByRole('tab', { name: 'Statement' }));
    expect(await screen.findByText('Invoice payment')).toBeTruthy();

    vi.mocked(api.post).mockResolvedValueOnce({ data: {} } as any);
    vi.mocked(api.get).mockResolvedValueOnce({ data: { accounts: [] } } as any);
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        account: {
          id: 'lacc_cash',
          code: '100.01',
          name: 'Main Cash',
          type: 'asset',
          currency: 'TRY',
          active: true,
          created_at: '',
          updated_at: '',
        },
        opening_balance_minor: 0,
        entries: [],
        total_count: 0,
        limit: 50,
        offset: 0,
        has_more: false,
      },
    } as any);

    await fireEvent.click(screen.getByText('Reverse'));
    const reasonInput = screen.getByLabelText('Reversal Reason');
    await fireEvent.input(reasonInput, { target: { value: 'Duplicate entry' } });
    await fireEvent.click(screen.getByText('Post Reversal'));

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/ledger/journals/ljrn_1/reverse',
        { reason: 'Duplicate entry' },
      );
    });
  });
});
