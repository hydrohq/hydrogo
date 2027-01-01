// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import ServicesTab from './ServicesTab.svelte';

describe('ServicesTab', () => {
  it('renders healthy, failing, and idle hook services', () => {
    render(ServicesTab, {
      props: {
        services: [
          {
            id: 'svc-ok',
            host: 'https://ok.example',
            calls: 10,
            failures: 0,
            last_at: '2026-01-01T00:00:00Z',
            last_event: 'order.paid',
            last_status: 200,
            timeout: '5s',
            used_by: ['orders'],
            schedules: [{ name: 'sync', cron: '0 * * * *' }],
          },
          {
            id: 'svc-fail',
            host: 'https://fail.example',
            calls: 3,
            failures: 2,
            last_error: '502 Bad Gateway',
            used_by: [],
            schedules: [],
          },
          {
            id: 'svc-idle',
            host: 'https://idle.example',
            calls: 0,
            failures: 0,
            used_by: [],
            schedules: [],
          },
        ] as never,
      },
    });
    expect(screen.getByText('svc-ok')).toBeTruthy();
    expect(screen.getByText('svc-fail')).toBeTruthy();
    expect(screen.getByText('svc-idle')).toBeTruthy();
  });
});
