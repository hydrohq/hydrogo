// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import GettingStarted from './GettingStarted.svelte';

describe('GettingStarted', () => {
  beforeEach(() => localStorage.clear());

  it('points the API step at the given content type', () => {
    render(GettingStarted, { props: { collectionId: 'faq' } });
    expect(screen.getByText(/\/api\/v1\/content\/faq$/)).toBeTruthy();
  });

  it('falls back to pages and stays hidden once dismissed', async () => {
    const first = render(GettingStarted, { props: {} });
    expect(screen.getByText(/\/api\/v1\/pages$/)).toBeTruthy();
    await fireEvent.click(screen.getByText('Hide'));
    expect(screen.queryByText(/\/api\/v1\/pages$/)).toBeNull();
    first.unmount();
    render(GettingStarted, { props: {} });
    expect(screen.queryByText(/\/api\/v1\/pages$/)).toBeNull();
  });
});
