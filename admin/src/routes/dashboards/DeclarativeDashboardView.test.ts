// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import DeclarativeDashboardView from './DeclarativeDashboardView.svelte';

vi.mock('$lib/api/client', () => ({
  api: {
    get: vi.fn(),
  },
}));

describe('DeclarativeDashboardView', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('renders KPI, bar chart, and summary table with exact decimals and updates on range change', async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === '/api/v1/admin/dashboards/sales_ops') {
        return {
          data: {
            dashboard: {
              id: 'sales_ops',
              title: 'Sales Operations',
              description: 'Pipeline metrics',
              default_range: '30d',
              date_field: 'closed_at',
              widgets: [
                {
                  id: 'total_rev',
                  type: 'kpi',
                  title: 'Total Revenue',
                  span: 1,
                  collection: 'deals',
                  metric: 'sum',
                  field: 'amount',
                  format: 'currency',
                  currency: 'TRY',
                },
                {
                  id: 'by_stage',
                  type: 'bar',
                  title: 'By Stage',
                  span: 2,
                  collection: 'deals',
                  metric: 'sum',
                  field: 'amount',
                  group_by: 'stage',
                  format: 'currency',
                  currency: 'TRY',
                },
                {
                  id: 'stage_table',
                  type: 'table',
                  title: 'Stage Summary',
                  span: 2,
                  collection: 'deals',
                  metric: 'count',
                  group_by: 'stage',
                },
              ],
            },
          },
        } as any;
      }
      return {
        data: {
          total: { count: 4, sums: { amount: '1500.75' } },
          groups: [
            { key: 'lead', count: 1, sums: { amount: '500.25' } },
            { key: 'won', count: 3, sums: { amount: '1000.50' } },
          ],
        },
      } as any;
    });

    render(DeclarativeDashboardView, { props: { id: 'sales_ops' } });

    expect(await screen.findByText('Sales Operations')).toBeTruthy();
    expect(await screen.findByText('₺1,500.75')).toBeTruthy();
    expect(screen.getAllByText('won').length).toBeGreaterThanOrEqual(2);

    const select = screen.getByLabelText('Date range') as HTMLSelectElement;
    await fireEvent.change(select, { target: { value: 'all' } });

    await waitFor(() => {
      expect(vi.mocked(api.get)).toHaveBeenCalledWith(
        '/api/v1/admin/content/deals/aggregate?metrics=count%2Csum%3Aamount',
      );
    });
  });

  it('renders error with request_id when dashboard fails to load', async () => {
    vi.mocked(api.get).mockRejectedValueOnce({
      message: 'you are not authorized to view this dashboard',
      requestId: 'req_dash_403',
    });

    render(DeclarativeDashboardView, { props: { id: 'exec_only' } });

    expect(await screen.findByText('you are not authorized to view this dashboard')).toBeTruthy();
    expect(screen.getByText('Request ID: req_dash_403')).toBeTruthy();
  });

  it('balances 3-KPI runs to lg:col-span-4 and keeps 4-KPI runs at lg:col-span-3', async () => {
    const mkWidgets = (count: number) => [
      ...Array.from({ length: count }, (_, i) => ({
        id: `kpi_${i + 1}`,
        type: 'kpi',
        title: `KPI ${i + 1}`,
        span: 1,
        collection: 'deals',
        metric: 'count',
      })),
      {
        id: 'bar_main',
        type: 'bar',
        title: 'Main Bar',
        span: 2,
        collection: 'deals',
        metric: 'count',
        group_by: 'stage',
      },
    ];

    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === '/api/v1/admin/dashboards/three_kpis') {
        return { data: { dashboard: { id: 'three_kpis', title: 'Three', widgets: mkWidgets(3) } } } as any;
      }
      if (url === '/api/v1/admin/dashboards/four_kpis') {
        return { data: { dashboard: { id: 'four_kpis', title: 'Four', widgets: mkWidgets(4) } } } as any;
      }
      return { data: { total: { count: 2 }, groups: [{ key: 'open', count: 2 }] } } as any;
    });

    const first = render(DeclarativeDashboardView, { props: { id: 'three_kpis' } });
    const kpi3 = await screen.findByTestId('dashboard-widget-kpi_1');
    expect(kpi3.className).toContain('lg:col-span-4');
    first.unmount();

    render(DeclarativeDashboardView, { props: { id: 'four_kpis' } });
    const kpi4 = await screen.findByTestId('dashboard-widget-kpi_1');
    expect(kpi4.className).toContain('lg:col-span-3');
  });
});
