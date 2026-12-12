// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { schema } from '$lib/stores/schema.svelte';
import { api } from '$lib/api/client';
import { router } from '$lib/router.svelte';
import NotificationPopover from './NotificationPopover.svelte';

vi.mock('$lib/api/client', () => ({
  api: { get: vi.fn(), post: vi.fn() },
}));

vi.mock('$lib/router.svelte', () => ({
  router: { navigate: vi.fn() },
}));

function notification(over: Partial<any> = {}) {
  return {
    id: 'n1',
    title: 'Comment added',
    message: 'Someone commented on your page',
    created_at: new Date().toISOString(),
    read: false,
    ...over,
  };
}

describe('NotificationPopover', () => {
  afterEach(() => {
    schema.schema = null as any;
    vi.mocked(api.get).mockReset();
    vi.mocked(api.post).mockReset();
  });

  it('draws no bell and fetches nothing when the pages module is off', async () => {
    // Arrange
    schema.schema = { modules: { pages: false } } as any;

    // Act
    render(NotificationPopover, { props: {} });

    // Assert
    expect(screen.queryByLabelText('Notifications')).toBeNull();
    expect(api.get).not.toHaveBeenCalled();
  });

  it('loads and shows notifications with an unread badge once opened', async () => {
    // Arrange
    schema.schema = { modules: { pages: true } } as any;
    vi.mocked(api.get).mockResolvedValue({ data: [notification()], metadata: { unread: 1 } });

    // Act
    render(NotificationPopover, { props: {} });
    await fireEvent.click(screen.getByLabelText('Notifications'));

    // Assert
    await waitFor(() => expect(screen.getByText('Comment added')).toBeTruthy());
  });

  it('shows an empty state when there are no notifications', async () => {
    // Arrange
    schema.schema = { modules: { pages: true } } as any;
    vi.mocked(api.get).mockResolvedValue({ data: [] });

    // Act
    render(NotificationPopover, { props: {} });
    await fireEvent.click(screen.getByLabelText('Notifications'));

    // Assert
    await waitFor(() => expect(screen.getByText('No new notifications')).toBeTruthy());
  });

  it('marks all as read, clearing the unread badge', async () => {
    // Arrange
    schema.schema = { modules: { pages: true } } as any;
    vi.mocked(api.get).mockResolvedValue({ data: [notification()], metadata: { unread: 1 } });
    vi.mocked(api.post).mockResolvedValue({});
    render(NotificationPopover, { props: {} });
    await fireEvent.click(screen.getByLabelText('Notifications'));
    await waitFor(() => expect(screen.getByText('Mark all read')).toBeTruthy());

    // Act
    await fireEvent.click(screen.getByText('Mark all read'));

    // Assert
    expect(api.post).toHaveBeenCalledWith('/api/v1/admin/notifications/read-all', {});
    await waitFor(() => expect(screen.queryByText('Mark all read')).toBeNull());
  });

  it('streams live commerce and workflow events over EventSource and navigates on toast click', async () => {
    const instances: any[] = [];
    class FakeEventSource {
      listeners: Record<string, ((ev: MessageEvent) => void)[]> = {};
      onopen: (() => void) | null = null;
      onerror: (() => void) | null = null;
      closed = false;
      url: string;
      constructor(url: string) {
        this.url = url;
        instances.push(this);
      }
      addEventListener(name: string, fn: (ev: MessageEvent) => void) {
        this.listeners[name] = [...(this.listeners[name] || []), fn];
      }
      removeEventListener(name: string, fn: (ev: MessageEvent) => void) {
        this.listeners[name] = (this.listeners[name] || []).filter((f) => f !== fn);
      }
      close() {
        this.closed = true;
      }
      emit(name: string, payload: unknown) {
        const ev = { data: JSON.stringify(payload) } as MessageEvent;
        (this.listeners[name] || []).forEach((fn) => fn(ev));
      }
    }

    vi.stubGlobal('EventSource', FakeEventSource);
    schema.schema = { modules: { pages: false, realtime: true } } as any;

    const { unmount } = render(NotificationPopover, { props: {} });
    expect(instances.length).toBe(1);
    expect(instances[0].url).toBe('/api/v1/realtime/events?channels=staff:commerce,staff:workflows');

    instances[0].onopen?.();
    instances[0].emit('staff:commerce', {
      id: 'ev_order_1',
      topic: 'staff:commerce',
      time: new Date().toISOString(),
      data: { event: 'order.paid', order_number: 'ORD-55', total_cents: 19900, currency: 'TRY' },
    });
    // Duplicate id ignored
    instances[0].emit('staff:commerce', {
      id: 'ev_order_1',
      topic: 'staff:commerce',
      time: new Date().toISOString(),
      data: { event: 'order.paid', order_number: 'ORD-55', total_cents: 19900, currency: 'TRY' },
    });

    await waitFor(() => expect(screen.getByText('Order paid: ORD-55')).toBeTruthy());
    await fireEvent.click(screen.getByText('Order paid: ORD-55'));
    expect(router.navigate).toHaveBeenCalledWith('/commerce/orders');

    instances[0].emit('staff:workflows', {
      id: 'ev_wf_1',
      topic: 'staff:workflows',
      time: new Date().toISOString(),
      data: { event: 'workflow.failed', workflow_id: 'sync_erp', step_id: 'push', error: 'timeout' },
    });
    await waitFor(() => expect(screen.getByText('Workflow failed: sync_erp')).toBeTruthy());

    await fireEvent.click(screen.getByLabelText('Notifications'));
    await waitFor(() => expect(screen.getByText('Live')).toBeTruthy());

    unmount();
    expect(instances[0].closed).toBe(true);
    vi.unstubAllGlobals();
  });
});
