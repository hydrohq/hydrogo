// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';

const { get, post, del, getCsrfToken, fetchCsrfToken, setCsrfToken } = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  del: vi.fn(),
  getCsrfToken: vi.fn(),
  fetchCsrfToken: vi.fn(),
  setCsrfToken: vi.fn(),
}));

vi.mock('$lib/api/client', () => ({
  api: { get, post, delete: del },
  getCsrfToken,
  fetchCsrfToken,
  setCsrfToken,
}));

import BackupsSecurityTab from './BackupsSecurityTab.svelte';

describe('BackupsSecurityTab', () => {
  const originalFetch = globalThis.fetch;
  const originalCreateObjectURL = window.URL.createObjectURL;
  const originalRevokeObjectURL = window.URL.revokeObjectURL;

  beforeEach(() => {
    get.mockReset();
    get.mockImplementation(async (endpoint: string) => {
      if (endpoint.includes('/backups')) {
        return { data: { enabled: true, recent: [] } };
      }
      return { data: [] };
    });
    post.mockReset();
    del.mockReset();
    getCsrfToken.mockReset();
    fetchCsrfToken.mockReset();
    setCsrfToken.mockReset();

    window.URL.createObjectURL = vi.fn(() => 'blob:http://localhost/backup');
    window.URL.revokeObjectURL = vi.fn();
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    window.URL.createObjectURL = originalCreateObjectURL;
    window.URL.revokeObjectURL = originalRevokeObjectURL;
    vi.restoreAllMocks();
  });

  it('sends X-CSRF-Token and credentials: include when downloading backup archive', async () => {
    getCsrfToken.mockReturnValue('csrf-initial-token');
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(new Blob(['archive']), {
        status: 200,
        headers: {
          'Content-Disposition': 'attachment; filename="kiziroglu-backup.tar.gz"',
          'X-CSRF-Token': 'csrf-rotated-token',
        },
      }),
    );
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

    render(BackupsSecurityTab);

    const openBtn = await screen.findByRole('button', { name: /Download Backup Archive|Yedek Arşivini İndir/i });
    await fireEvent.click(openBtn);

    const pwdInput = await screen.findByLabelText(/Administrator Password|Yönetici Parolası/i);
    await fireEvent.input(pwdInput, { target: { value: 'super-secret-pwd' } });

    const form = pwdInput.closest('form');
    expect(form).toBeTruthy();
    await fireEvent.submit(form!);

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(1);
      expect(clickSpy).toHaveBeenCalledTimes(1);
    });

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/api/v1/admin/backups');
    expect(init.method).toBe('POST');
    expect(init.credentials).toBe('include');
    expect(init.headers).toMatchObject({
      'Content-Type': 'application/json',
      'X-Requested-With': 'XMLHttpRequest',
      'X-CSRF-Token': 'csrf-initial-token',
    });
    expect(setCsrfToken).toHaveBeenCalledWith('csrf-rotated-token');
  });

  it('refreshes CSRF token and retries once on 403 invalid or missing csrf token', async () => {
    getCsrfToken.mockReturnValue('stale-token');
    fetchCsrfToken.mockResolvedValue('fresh-token');

    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ code: 'HTTP_403', message: 'invalid or missing csrf token' }), {
          status: 403,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(new Blob(['archive']), {
          status: 200,
          headers: {
            'Content-Disposition': 'attachment; filename="kiziroglu-backup.tar.gz"',
          },
        }),
      );
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

    render(BackupsSecurityTab);

    const openBtn = await screen.findByRole('button', { name: /Download Backup Archive|Yedek Arşivini İndir/i });
    await fireEvent.click(openBtn);

    const pwdInput = await screen.findByLabelText(/Administrator Password|Yönetici Parolası/i);
    await fireEvent.input(pwdInput, { target: { value: 'super-secret-pwd' } });

    const form = pwdInput.closest('form');
    await fireEvent.submit(form!);

    await waitFor(() => {
      expect(fetchCsrfToken).toHaveBeenCalledTimes(1);
      expect(fetchMock).toHaveBeenCalledTimes(2);
      expect(clickSpy).toHaveBeenCalledTimes(1);
    });

    const [, secondInit] = fetchMock.mock.calls[1] as [string, RequestInit];
    expect(secondInit.headers).toMatchObject({
      'X-CSRF-Token': 'fresh-token',
    });
  });
});
