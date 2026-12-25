// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { i18n } from '$lib/i18n/index.svelte';
import LedgerReportsTab from './LedgerReportsTab.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn() },
  };
});

describe('LedgerReportsTab', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
  });

  it('renders balanced Trial Balance and switches to AR Aging', async () => {
    (api.get as any).mockImplementation((url: string) => {
      if (url.includes('trial-balance')) {
        return Promise.resolve({
          data: {
            as_of: '2026-12-25',
            balanced: true,
            total_debit_decimal: '1150.75',
            total_credit_decimal: '1150.75',
            discrepancy_decimal: '0.00',
            rows: [
              { account_id: 'a1', code: '120.01', name: 'Customer Acme', type: 'asset', currency: 'TRY', debit_decimal: '1150.75', credit_decimal: '0.00', net_debit_decimal: '1150.75', net_credit_decimal: '0.00' },
            ],
          },
        });
      }
      return Promise.resolve({
        data: {
          kind: 'ar',
          as_of: '2026-12-25',
          total_0_30_decimal: '100.50',
          total_31_60_decimal: '200.25',
          total_61_90_decimal: '300.00',
          total_over_90_decimal: '400.00',
          grand_total_decimal: '1000.75',
          rows: [
            { account_id: 'a1', code: '120.01', name: 'Customer Acme', currency: 'TRY', current_0_30_decimal: '100.50', days_31_60_decimal: '200.25', days_61_90_decimal: '300.00', days_over_90_decimal: '400.00', total_decimal: '1000.75' },
          ],
        },
      });
    });

    render(LedgerReportsTab);
    await waitFor(() => {
      expect(screen.getByText('Balanced (0.00)')).toBeTruthy();
      expect(screen.getAllByText('1150.75').length).toBeGreaterThanOrEqual(2);
    });

    await fireEvent.click(screen.getByText('AR Aging (Receivables)'));
    await waitFor(() => {
      expect(screen.getAllByText('1000.75').length).toBeGreaterThanOrEqual(2);
      expect(screen.getAllByText('400.00').length).toBeGreaterThanOrEqual(2);
    });
  });
});
