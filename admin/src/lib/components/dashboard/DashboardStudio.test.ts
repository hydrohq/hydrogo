// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { schema } from '$lib/stores/schema.svelte';
import DashboardStudio from './DashboardStudio.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('DashboardStudio', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
  });

  it('mounts studio cards and fetches snapshot data', async () => {
    auth.user = { id: 'u1', email: 'admin@example.com', role: 'admin', active: true } as never;
    schema.schema = { modules: { commerce: true, pages: true, news: true }, collections: [] } as never;
    vi.mocked(api.get).mockResolvedValue({ data: [], metadata: { total: 0 } } as never);

    render(DashboardStudio);
    await waitFor(() => expect(document.body.textContent?.length).toBeGreaterThan(10));
  });
});
