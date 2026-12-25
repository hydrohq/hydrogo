// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import ActivityHeatmapCard from './ActivityHeatmapCard.svelte';

describe('ActivityHeatmapCard', () => {
  it('renders 7x6 matrix, updates live readout on focus, and switches to table view', async () => {
    const timestamps = [
      '2026-12-21T10:15:00',
      '2026-12-21T10:45:00',
      '2026-12-21T11:00:00',
      '2026-12-22T15:30:00',
    ];
    const { container } = render(ActivityHeatmapCard, {
      props: { title: 'Activity heatmap', timestamps },
    });

    const cells = container.querySelectorAll('button[data-cell]');
    expect(cells.length).toBe(42);

    const mondayMorning = container.querySelector('button[data-cell="0-2"]') as HTMLButtonElement;
    expect(mondayMorning.getAttribute('aria-label')).toContain('3');
    await fireEvent.focus(mondayMorning);
    expect(screen.getByText('3')).toBeTruthy();

    await fireEvent.click(screen.getByRole('button', { name: 'Table' }));
    expect(screen.getByRole('table')).toBeTruthy();
  });
});
