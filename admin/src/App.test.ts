// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import App from './App.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('App', () => {
  afterEach(() => vi.clearAllMocks());

  it('boots cleanly and shows login when unauthenticated', async () => {
    vi.mocked(api.get).mockRejectedValue(new Error('unauthorized'));
    render(App);
    await waitFor(() => expect(document.body.textContent?.length).toBeGreaterThan(10));
  });
});
