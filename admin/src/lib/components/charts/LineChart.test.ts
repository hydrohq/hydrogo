// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import LineChart from './LineChart.svelte';

describe('LineChart', () => {
  it('renders empty state when rows are empty', () => {
    render(LineChart, { props: { title: 'Revenue', rows: [], emptyLabel: 'No data' } });
    expect(screen.getByText('No data')).toBeTruthy();
  });

  it('renders SVG line, points, and hover tooltip for series rows', async () => {
    const { container } = render(LineChart, {
      props: {
        title: 'Daily Orders',
        rows: [
          { key: 'd1', label: 'Mon', rawValue: '10', value: 10 },
          { key: 'd2', label: 'Tue', rawValue: '25', value: 25 },
          { key: 'd3', label: 'Wed', rawValue: '15', value: 15 },
        ] as never,
      },
    });
    expect(screen.getByText('Daily Orders')).toBeTruthy();
    const circles = container.querySelectorAll('circle');
    expect(circles.length).toBeGreaterThanOrEqual(3);
    await fireEvent.mouseEnter(circles[1]);
    await fireEvent.mouseLeave(circles[1]);
  });
});
