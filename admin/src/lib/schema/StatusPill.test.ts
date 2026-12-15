// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { render } from '@testing-library/svelte';
import StatusPill from './StatusPill.svelte';

describe('StatusPill', () => {
  it('renders semantic tones for status values', () => {
    const paid = render(StatusPill, { props: { value: 'paid' } });
    expect(paid.getByTestId('status-pill').dataset.tone).toBe('emerald');
    expect(paid.getByTestId('status-pill').textContent?.trim()).toBe('Paid');
    paid.unmount();

    const sent = render(StatusPill, { props: { value: 'sent' } });
    expect(sent.getByTestId('status-pill').dataset.tone).toBe('sky');
    sent.unmount();

    const cancelled = render(StatusPill, { props: { value: 'cancelled' } });
    expect(cancelled.getByTestId('status-pill').dataset.tone).toBe('rose');
    cancelled.unmount();
  });

  it('prefers explicit option label when provided and falls back cleanly on empty', () => {
    const custom = render(StatusPill, {
      props: {
        value: 'in_progress',
        options: [{ value: 'in_progress', label: 'In Review' }],
      },
    });
    expect(custom.getByTestId('status-pill').textContent?.trim()).toBe('In Review');
    custom.unmount();

    const empty = render(StatusPill, { props: { value: '' } });
    expect(empty.queryByTestId('status-pill')).toBeNull();
    expect(empty.container.textContent?.trim()).toBe('—');
    empty.unmount();
  });
});
