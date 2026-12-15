// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  checkAuth: vi.fn(),
  loadSchema: vi.fn(),
  navigate: vi.fn(),
  token: 'test-setup-token',
}));

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      get: mocks.get,
      post: mocks.post,
    },
  };
});

vi.mock('$lib/stores/auth.svelte', () => ({
  auth: { checkAuth: mocks.checkAuth },
}));

vi.mock('$lib/stores/schema.svelte', () => ({
  schema: { loadSchema: mocks.loadSchema },
}));

vi.mock('$lib/router.svelte', () => ({
  router: {
    get query() {
      return new URLSearchParams(mocks.token ? `token=${mocks.token}` : '');
    },
    navigate: mocks.navigate,
  },
}));

import SetupView from './SetupView.svelte';

describe('SetupView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.token = 'valid-token';
  });

  it('renders the setup form when status reports a valid token and submits admin creation', async () => {
    mocks.get.mockResolvedValue({
      data: {
        required: true,
        token_valid: true,
        expired: false,
        presets: [
          { id: 'minimal', label: 'Minimal', description: 'pages, media and site settings only' },
          { id: 'blog', label: 'Blog', description: 'news/blog posts, pages, media' },
        ],
      },
    });
    mocks.post.mockResolvedValue({ data: { user: { id: 'u1' }, preset: 'blog' } });
    mocks.checkAuth.mockResolvedValue(true);
    mocks.loadSchema.mockResolvedValue(undefined);

    render(SetupView);

    await waitFor(() => {
      expect(screen.getByText('Create your admin account')).toBeTruthy();
    });

    const emailInput = screen.getByPlaceholderText('admin@example.com');
    const pwdInput = screen.getByPlaceholderText('At least 8 characters');
    const confirmInput = screen.getByPlaceholderText('Repeat new password');
    const select = screen.getByLabelText('Starter preset (optional)');

    await fireEvent.input(emailInput, { target: { value: 'founder@example.com' } });
    await fireEvent.input(pwdInput, { target: { value: 'Amber-River7!Cedar' } });
    await fireEvent.input(confirmInput, { target: { value: 'Amber-River7!Cedar' } });
    await fireEvent.change(select, { target: { value: 'blog' } });

    const submitBtn = screen.getByRole('button', { name: /Create admin/i });
    await fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(mocks.post).toHaveBeenCalledWith(
        '/api/v1/admin/setup',
        {
          token: 'valid-token',
          email: 'founder@example.com',
          password: 'Amber-River7!Cedar',
          preset: 'blog',
        },
        { noAuthRedirect: true },
      );
      expect(mocks.checkAuth).toHaveBeenCalledOnce();
      expect(mocks.loadSchema).toHaveBeenCalledWith(true);
      expect(mocks.navigate).toHaveBeenCalledWith('/dashboard');
    });
  });

  it('shows completed state when setup status returns 410 Gone', async () => {
    const { ApiClientError } = await import('$lib/api/client');
    mocks.get.mockRejectedValue(
      new ApiClientError({ code: 'gone', message: 'already completed', request_id: 'req-1' }, 410),
    );

    render(SetupView);

    await waitFor(() => {
      expect(screen.getByText('Setup is already complete')).toBeTruthy();
    });
  });

  it('shows expired notice when token is expired', async () => {
    mocks.get.mockResolvedValue({
      data: {
        required: true,
        token_valid: false,
        expired: true,
        presets: [],
      },
    });

    render(SetupView);

    await waitFor(() => {
      expect(screen.getByText('Setup link expired')).toBeTruthy();
    });
  });

  it('shows only the no-preset option when the server offers no presets', async () => {
    mocks.get.mockResolvedValue({
      data: {
        required: true,
        token_valid: true,
        expired: false,
        content_types_present: true,
        presets: [],
      },
    });

    render(SetupView);

    await waitFor(() => {
      expect(screen.getByText('Create your admin account')).toBeTruthy();
    });
    const options = screen.getAllByRole('option').map((option) => option.textContent || '');
    expect(options).toHaveLength(1);
    expect(options[0]).not.toMatch(/Minimal|Blog|Commerce|CRM/);
  });
});
