// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import RingDonutCard from './RingDonutCard.svelte';

describe('RingDonutCard', () => {
  it('updates center readout on legend focus and uses rounded caps for large slices', async () => {
    const { container } = render(RingDonutCard, {
      props: {
        title: 'Orders by status',
        centerValue: '10',
        centerLabel: 'Orders',
        slices: [
          { label: 'Paid', value: 7, color: '#22c55e' },
          { label: 'Pending', value: 3, color: '#f59e0b' },
        ],
      },
    });

    const circles = container.querySelectorAll('g circle');
    expect(circles.length).toBe(2);
    expect(circles[0].getAttribute('stroke-linecap')).toBe('round');

    expect(screen.getByText('10')).toBeTruthy();
    const paidBtn = screen.getByRole('button', { name: /Paid/ });
    await fireEvent.focus(paidBtn);
    expect(screen.getByText('7', { selector: 'span.text-lg' })).toBeTruthy();
    await fireEvent.blur(paidBtn);
    expect(screen.getByText('10', { selector: 'span.text-lg' })).toBeTruthy();
  });
});
