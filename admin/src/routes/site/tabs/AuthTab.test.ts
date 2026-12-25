// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { confirmAction } from '$lib/confirm';
import { i18n } from '$lib/i18n/index.svelte';

vi.mock('$lib/confirm', () => ({
  confirmAction: vi.fn(async () => true),
}));

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  put: vi.fn(),
  loadBranding: vi.fn(),
}));

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      get: mocks.get,
      put: mocks.put,
    },
  };
});

vi.mock('$lib/stores/branding.svelte', () => ({
  brandingStore: { load: mocks.loadBranding },
}));

import AuthTab from './AuthTab.svelte';

describe('AuthTab', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(confirmAction).mockResolvedValue(true);
    i18n.locale = 'en';
  });

  it('lists OAuth providers and toggles a configured provider', async () => {
    mocks.get.mockResolvedValue({
      data: {
        providers: [
          {
            id: 'google',
            label: 'Google',
            configured: true,
            enabled: true,
            callback_url: 'http://127.0.0.1:8080/auth/oauth/google/callback',
            member_callback_url: 'http://127.0.0.1:8080/member/oauth/google/callback',
            env_vars: ['HYDRO_OAUTH_GOOGLE_CLIENT_ID', 'HYDRO_OAUTH_GOOGLE_CLIENT_SECRET'],
          },
          {
            id: 'github',
            label: 'GitHub',
            configured: false,
            enabled: false,
            callback_url: 'http://127.0.0.1:8080/auth/oauth/github/callback',
            member_callback_url: 'http://127.0.0.1:8080/member/oauth/github/callback',
            env_vars: ['HYDRO_OAUTH_GITHUB_CLIENT_ID', 'HYDRO_OAUTH_GITHUB_CLIENT_SECRET'],
          },
        ],
      },
    });
    mocks.put.mockResolvedValue({
      data: {
        providers: [
          {
            id: 'google',
            label: 'Google',
            configured: true,
            enabled: false,
            callback_url: 'http://127.0.0.1:8080/auth/oauth/google/callback',
            member_callback_url: 'http://127.0.0.1:8080/member/oauth/google/callback',
            env_vars: ['HYDRO_OAUTH_GOOGLE_CLIENT_ID', 'HYDRO_OAUTH_GOOGLE_CLIENT_SECRET'],
          },
        ],
      },
    });
    mocks.loadBranding.mockResolvedValue(undefined);

    render(AuthTab);

    await waitFor(() => {
      expect(screen.getByText('Google')).toBeTruthy();
      expect(screen.getByText('Enabled')).toBeTruthy();
      expect(screen.getByText('Not configured')).toBeTruthy();
    });

    vi.mocked(confirmAction).mockResolvedValueOnce(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Disable' }));
    expect(mocks.put).not.toHaveBeenCalled();

    await fireEvent.click(screen.getByRole('button', { name: 'Disable' }));

    await waitFor(() => {
      expect(confirmAction).toHaveBeenCalledTimes(2);
      expect(mocks.put).toHaveBeenCalledWith('/api/v1/admin/auth/oauth', {
        provider: 'google',
        enabled: false,
      });
      expect(mocks.loadBranding).toHaveBeenCalledOnce();
    });
  });
});
