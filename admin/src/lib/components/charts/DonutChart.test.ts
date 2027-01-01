// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import DonutChart from './DonutChart.svelte';

describe('DonutChart', () => {
  it('renders empty state when rows are empty', () => {
    render(DonutChart, { props: { title: 'Channels', rows: [], emptyLabel: 'Nothing here' } });
    expect(screen.getByText('Nothing here')).toBeTruthy();
  });

  it('renders SVG segments and handles hover state', async () => {
    const { container } = render(DonutChart, {
      props: {
        title: 'Sales Mix',
        rows: [
          { key: 'web', label: 'Web', rawValue: '60', value: 60 },
          { key: 'app', label: 'App', rawValue: '40', value: 40 },
        ] as never,
      },
    });
    expect(screen.getByText('Sales Mix')).toBeTruthy();
    const circles = container.querySelectorAll('circle');
    expect(circles.length).toBeGreaterThanOrEqual(2);
    await fireEvent.mouseEnter(circles[0]);
    await fireEvent.mouseLeave(circles[0]);
  });
});
