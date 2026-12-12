// @vitest-environment jsdom
import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import UpdatesTab from './UpdatesTab.svelte';

describe('UpdatesTab', () => {
  const baseProps = {
    currentVersion: '0.14.1',
    updating: false,
    checkingUpdates: false,
    updateMessage: null,
    updateError: null,
    savingPolicy: false,
    policyMessage: null,
    policyError: null,
    telemetry: null,
    telemetryBusy: false,
    telemetryMessage: null,
    telemetryError: null,
    onCheckUpdates: vi.fn(),
    onApplyUpdate: vi.fn(),
    onSaveAutoUpdatePolicy: vi.fn(),
    onSaveTelemetry: vi.fn(),
  };

  it('shows custom build lock card with compiled plugins, Go version, and rebuild command while hiding stock update button', () => {
    render(UpdatesTab, {
      props: {
        ...baseProps,
        updates: {
          current_version: '0.14.1',
          latest_version: '0.15.0',
          update_available: true,
          release_track: 'stable',
          edition: 'custom',
          custom_build: true,
          built_plugins: ['example.com/crm@v1.0.0'],
          built_go_version: 'go1.27.5',
          rebuild_command: 'hydro build --core v0.15.0 --with example.com/crm@v1.0.0',
          runtime_mode: 'standalone',
          can_self_update: false,
          min_go_version: '1.27.5',
          upgrade_steps: ['Run hydro backup before rebuild'],
          breaking_changes: ['Stock overwrite locked'],
          requires_backup: true,
          checked_at: '2026-12-13T00:00:00Z',
        },
        autoUpdatePolicy: {
          channel: 'off',
          release_track: 'stable',
          window_start_hour: 3,
          window_end_hour: 5,
          env_locked: false,
        },
      },
    });

    expect(screen.getByText('Custom Build (Stock Self-Update Locked)')).toBeTruthy();
    expect(screen.getByText('example.com/crm@v1.0.0')).toBeTruthy();
    expect(screen.getByText(/go1\.27\.5/)).toBeTruthy();
    expect(screen.getByText('hydro build --core v0.15.0 --with example.com/crm@v1.0.0')).toBeTruthy();
    expect(screen.getByText('Run hydro backup before rebuild')).toBeTruthy();
    expect(screen.getByText('Stock overwrite locked')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Update to 0\.15\.0/i })).toBeNull();
  });

  it('displays prerelease warning and forwards selected release track when saving policy', async () => {
    const onSave = vi.fn();
    render(UpdatesTab, {
      props: {
        ...baseProps,
        onSaveAutoUpdatePolicy: onSave,
        updates: {
          current_version: '0.14.1',
          latest_version: '0.15.0-alpha.1',
          update_available: true,
          release_track: 'alpha',
          edition: 'core',
          runtime_mode: 'standalone',
          can_self_update: true,
          checked_at: '2026-12-13T00:00:00Z',
        },
        autoUpdatePolicy: {
          channel: 'patch',
          release_track: 'alpha',
          window_start_hour: 3,
          window_end_hour: 5,
          env_locked: false,
        },
      },
    });

    expect(screen.getByText(/Prerelease track \(alpha\) active/i)).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: /Save Policy/i }));
    expect(onSave).toHaveBeenCalledWith('patch', 'alpha', 3, 5);
  });
});
