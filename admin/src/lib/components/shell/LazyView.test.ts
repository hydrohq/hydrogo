// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import LazyViewTestHost from './LazyViewTestHost.svelte';

describe('LazyView', () => {
  it('reactively forwards updated props without freezing initial props', async () => {
    const view = render(LazyViewTestHost, { props: { collectionType: 'appointments' } });

    expect((await screen.findByTestId('lazy-child')).textContent).toBe('collection:appointments');

    await view.rerender({ collectionType: 'invoices' });
    expect((await screen.findByTestId('lazy-child')).textContent).toBe('collection:invoices');
  });
});
