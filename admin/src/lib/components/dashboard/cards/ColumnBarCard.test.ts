// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import ColumnBarCard from './ColumnBarCard.svelte';

describe('ColumnBarCard', () => {
  const items = [
    { label: 'Mon', value: 120, formattedValue: '$120' },
    { label: 'Tue', value: 340, formattedValue: '$340' },
    { label: 'Wed', value: 210, formattedValue: '$210', highlight: true },
  ];

  it('navigates bars with keyboard and toggles table view', async () => {
    const { container } = render(ColumnBarCard, {
      props: { title: 'Daily revenue', items },
    });

    const app = screen.getByRole('application');
    await fireEvent.keyDown(app, { key: 'ArrowRight' });
    expect(container.querySelector('[aria-live="polite"]')?.textContent).toContain('Mon: $120');
    await fireEvent.keyDown(app, { key: 'ArrowRight' });
    expect(container.querySelector('[aria-live="polite"]')?.textContent).toContain('Tue: $340');

    await fireEvent.click(screen.getByRole('button', { name: 'Table' }));
    expect(screen.getByRole('table')).toBeTruthy();
    expect(screen.getByText('$340')).toBeTruthy();
  });
});
