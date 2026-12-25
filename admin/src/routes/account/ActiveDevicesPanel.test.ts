// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { confirmAction } from '$lib/confirm';
import ActiveDevicesPanel from './ActiveDevicesPanel.svelte';

vi.mock('$lib/confirm', () => ({
  confirmAction: vi.fn(async () => true),
}));

vi.mock('$lib/api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
    delete: vi.fn(),
  },
}));

describe('ActiveDevicesPanel', () => {
  afterEach(() => {
    vi.clearAllMocks();
    vi.mocked(confirmAction).mockResolvedValue(true);
  });

  it('lists self-service mobile devices, confirms revoke, skips on cancel, and revokes all', async () => {
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        devices: [
          {
            device_id: 'ios-1',
            device_name: 'Clinic iPad',
            platform: 'ios',
            created_at: '2026-12-14T10:00:00Z',
            last_used_at: '2026-12-14T12:00:00Z',
            is_current: true,
          },
        ],
      },
    } as any);
    vi.mocked(api.delete).mockResolvedValueOnce({} as any);
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        devices: [
          {
            device_id: 'and-2',
            device_name: 'Field Android',
            platform: 'android',
            created_at: '2026-12-14T10:00:00Z',
            last_used_at: '2026-12-14T12:00:00Z',
            is_current: false,
          },
        ],
      },
    } as any);
    vi.mocked(api.post).mockResolvedValueOnce({} as any);
    vi.mocked(api.get).mockResolvedValueOnce({ data: { devices: [] } } as any);

    render(ActiveDevicesPanel, { props: {} });

    expect(await screen.findByText('Clinic iPad')).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith('/api/v1/admin/account/devices');

    // Cancel path does not delete
    vi.mocked(confirmAction).mockResolvedValueOnce(false);
    await fireEvent.click(screen.getByText('Revoke'));
    expect(api.delete).not.toHaveBeenCalled();

    // Confirm path deletes
    await fireEvent.click(screen.getByText('Revoke'));
    await waitFor(() => {
      expect(api.delete).toHaveBeenCalledWith('/api/v1/admin/account/devices/ios-1');
    });

    expect(await screen.findByText('Field Android')).toBeTruthy();
    await fireEvent.click(screen.getByText('Revoke All Devices'));
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/api/v1/admin/account/devices/revoke-all', {});
    });
  });

  it('uses admin endpoints when userId prop is provided', async () => {
    vi.mocked(api.get).mockResolvedValueOnce({
      data: {
        devices: [
          {
            device_id: 'ios-staff-9',
            device_name: 'Staff Phone',
            platform: 'ios',
            created_at: '2026-12-14T10:00:00Z',
            last_used_at: '2026-12-14T12:00:00Z',
            is_current: false,
          },
        ],
      },
    } as any);
    vi.mocked(api.delete).mockResolvedValueOnce({} as any);
    vi.mocked(api.get).mockResolvedValueOnce({ data: { devices: [] } } as any);

    render(ActiveDevicesPanel, { props: { userId: 'usr_9' } });

    expect(await screen.findByText('Staff Phone')).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith('/api/v1/admin/users/usr_9/devices');

    await fireEvent.click(screen.getByText('Revoke'));
    await waitFor(() => {
      expect(api.delete).toHaveBeenCalledWith('/api/v1/admin/users/usr_9/devices/ios-staff-9');
    });
  });
});
