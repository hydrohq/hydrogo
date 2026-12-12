// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { router } from '$lib/router.svelte';
import { schema } from '$lib/stores/schema.svelte';
import { sidebar } from '$lib/stores/sidebar.svelte';
import { sidebarData } from '$lib/stores/sidebarData.svelte';
import { auth } from '$lib/stores/auth.svelte';
import { theme } from '$lib/stores/theme.svelte';
import { api } from '$lib/api/client';
import Sidebar from './Sidebar.svelte';
import Header from './Header.svelte';

vi.mock('$lib/api/client', () => ({
  api: { get: vi.fn(), post: vi.fn().mockResolvedValue({}) },
}));

describe('App-Mode shell, live badges/queues, forced-light & minimal-rail', () => {
  afterEach(() => {
    schema.schema = null as any;
    auth.user = null;
    auth.permissions = [];
    sidebar.open = true;
    sidebar.mobileOpen = false;
    sidebarData.reset();
    theme.setForcedLight(false);
    router.navigate('/dashboard');
    vi.mocked(api.get).mockReset();
  });

  it('renders custom app navigation, hides CMS chrome, and shows live badges and queue progress in app_mode', async () => {
    auth.user = { id: 'u1', email: 'staff@example.com', role: 'operator', active: true } as any;
    schema.schema = {
      version: 1,
      modules: { pages: true, news: true, collections: true },
      resources: [
        { id: 'patients', label: 'Patient', plural: 'Patients', source: 'content_type', fields: [] },
        { id: 'blog_posts', label: 'Blog', plural: 'Blog Posts', source: 'content_type', fields: [] },
      ],
      app_shell: {
        app_mode: true,
        default_route: '/schedule',
        hide_quick_create: true,
        show_system: false,
        has_sidebar_data: true,
        show_collections: ['patients'],
        sidebar_groups: [
          {
            id: 'ops',
            label: 'Operations',
            items: [
              { id: 'sched', label: 'Schedule', path: '/schedule', icon: 'calendar', badge_key: 'pending_visits' },
              { id: 'cash', label: 'Cashbox', path: '/cashbox', icon: 'wallet', badge_key: 'overdue_invoices' },
            ],
          },
        ],
      },
    } as any;

    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === '/api/v1/admin/sidebar-data') {
        return Promise.resolve({
          data: {
            badges: {
              pending_visits: { count: 23, tone: 'info' },
              overdue_invoices: { count: 6, tone: 'warning' },
            },
            queues: [
              {
                id: 'ops-queues',
                title: 'Action Queues',
                slot: 'sidebar-bottom',
                items: [
                  { id: 'q1', label: 'Missing Payments', count: 9, href: '/cashbox', tone: 'danger' },
                  { id: 'q2', label: 'Monthly Target', value_text: '78%', progress: 78, tone: 'success' },
                ],
              },
            ],
          },
        } as any);
      }
      return Promise.resolve({ data: {} } as any);
    });

    render(Sidebar, { props: {} });

    // Custom app groups shown, CMS menus hidden
    expect(screen.getByTitle('Schedule')).toBeTruthy();
    expect(screen.getByTitle('Cashbox')).toBeTruthy();
    expect(screen.queryByTitle('Pages')).toBeNull();
    expect(screen.queryByTitle('News')).toBeNull();
    expect(screen.queryByTitle('Quick Create')).toBeNull();
    expect(screen.queryByTitle('Telemetry')).toBeNull();

    // Whitelisted collection shown, others hidden
    expect(screen.getByTitle('Patients')).toBeTruthy();
    expect(screen.queryByTitle('Blog Posts')).toBeNull();

    // Live counters and bottom queue widget appear
    expect(await screen.findByText('23')).toBeTruthy();
    expect(screen.getByText('6')).toBeTruthy();
    expect(screen.getByText('Missing Payments')).toBeTruthy();
    expect(screen.getByText('Monthly Target')).toBeTruthy();
    expect(screen.getByText('78%')).toBeTruthy();

    await fireEvent.click(screen.getByTitle('Schedule'));
    expect(router.path).toBe('/schedule');
  });

  it('hides theme toggles when force_light is active and resolves app title + header-right queue chips in Header', async () => {
    theme.setForcedLight(true);
    schema.schema = {
      version: 1,
      modules: {},
      resources: [],
      app_shell: {
        app_mode: true,
        show_system: false,
        has_sidebar_data: true,
        sidebar_groups: [
          {
            id: 'ops',
            label: 'Operations',
            items: [{ id: 'sched', label: 'Schedule', path: '/schedule', icon: 'calendar' }],
          },
        ],
      },
    } as any;
    sidebarData.queues = [
      {
        id: 'hdr',
        title: 'Live Header',
        slot: 'header-right',
        items: [{ id: 'h1', label: 'Waiting', count: 4, href: '/schedule', tone: 'info' }],
      },
    ];
    router.navigate('/schedule');

    render(Header, { props: {} });

    expect(screen.getByRole('heading', { name: 'Schedule' })).toBeTruthy();
    expect(screen.queryByLabelText('Toggle theme')).toBeNull();
    expect(screen.getByTestId('header-queue-chip')).toBeTruthy();
    expect(screen.getByText('Waiting')).toBeTruthy();
    expect(screen.getByText('4')).toBeTruthy();
  });

  it('collapses sidebar by default when minimal-rail preset is active', () => {
    sidebar.applyPresetDefault('minimal-rail');
    expect(sidebar.open).toBe(false);
    sidebar.applyPresetDefault('soft-app');
    expect(sidebar.open).toBe(true);
  });
});
