// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import MultiLineChartCard from './MultiLineChartCard.svelte';

describe('MultiLineChartCard', () => {
  const points = Array.from({ length: 14 }, (_, i) => ({
    label: `Dec ${i + 2}`,
    a: i % 2 === 0 ? 4000 : 0,
    b: i % 3 === 0 ? 2 : 1,
    formattedA: `${i % 2 === 0 ? 4000 : 0}`,
    formattedB: `${i % 3 === 0 ? 2 : 1} orders`,
  }));

  it('renders independent right-axis ticks in dualAxis mode and prevents crowded trailing X labels', () => {
    const { container } = render(MultiLineChartCard, {
      props: {
        title: 'Collected vs order count',
        seriesALabel: 'Revenue',
        seriesBLabel: 'Orders',
        points,
        dualAxis: true,
        formatTick: (v: number) => (v >= 1000 ? `${Math.round(v / 1000)}K` : String(Math.round(v))),
        formatTickB: (v: number) => String(Math.round(v)),
      },
    });

    const rightTicks = Array.from(container.querySelectorAll('text[data-axis="right"]')).map((el) => el.textContent?.trim());
    expect(rightTicks).toEqual(['0', '2', '3']);

    const xLabels = Array.from(container.querySelectorAll('text[data-x-label]')).map((el) => el.getAttribute('data-x-label'));
    expect(xLabels[0]).toBe('Dec 2');
    expect(xLabels[xLabels.length - 1]).toBe('Dec 15');
    expect(xLabels).not.toContain('Dec 14');
  });

  it('toggles between chart and table views and supports keyboard navigation', async () => {
    const { container } = render(MultiLineChartCard, {
      props: {
        title: 'Collected vs order count',
        seriesALabel: 'Revenue',
        seriesBLabel: 'Orders',
        points,
      },
    });

    const app = screen.getByRole('application');
    await fireEvent.keyDown(app, { key: 'ArrowRight' });
    expect(container.querySelector('[aria-live="polite"]')?.textContent).toContain('Dec 2');
    await fireEvent.keyDown(app, { key: 'End' });
    expect(container.querySelector('[aria-live="polite"]')?.textContent).toContain('Dec 15');
    await fireEvent.keyDown(app, { key: 'Escape' });

    await fireEvent.click(screen.getByRole('button', { name: 'Table' }));
    expect(screen.getByRole('table')).toBeTruthy();
    expect(screen.getByText('Dec 15')).toBeTruthy();
  });
});
