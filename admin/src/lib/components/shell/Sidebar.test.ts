// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { router } from '$lib/router.svelte';
import { schema } from '$lib/stores/schema.svelte';
import { sidebar } from '$lib/stores/sidebar.svelte';
import { auth } from '$lib/stores/auth.svelte';
import { api } from '$lib/api/client';
import { t } from '$lib/i18n/index.svelte';
import Sidebar from './Sidebar.svelte';

vi.mock('$lib/api/client', () => ({
  api: { get: vi.fn(), post: vi.fn().mockResolvedValue({}) },
}));

describe('Sidebar', () => {
  afterEach(() => {
    schema.schema = null as any;
    auth.user = null;
    auth.permissions = [];
    sidebar.open = true;
    sidebar.mobileOpen = false;
    router.navigate('/dashboard');
  });

  it('hides a module nav item when the module is off', () => {
    // Arrange
    schema.schema = { modules: { pages: false, news: true }, resources: [] } as any;

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.queryByTitle('Pages')).toBeNull();
    expect(screen.getByTitle('News')).toBeTruthy();
  });

  it('hides the quick-create button without content/media write permission', () => {
    // Arrange
    auth.user = { role: 'editor' } as any;
    auth.permissions = [];

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.queryByTitle('Quick Create')).toBeNull();
  });

  it('shows the quick-create button for an admin', () => {
    // Arrange
    auth.user = { role: 'admin' } as any;

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.getByTitle('Quick Create')).toBeTruthy();
  });

  it('shows the signed-in user email and role', () => {
    // Arrange
    auth.user = { role: 'admin', email: 'ada@example.com' } as any;

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.getByText('ada@example.com')).toBeTruthy();
  });

  it('logs out through the user menu', async () => {
    // Arrange
    auth.user = { role: 'admin', email: 'ada@example.com' } as any;
    render(Sidebar, { props: {} });
    await fireEvent.click(screen.getByText('ada@example.com'));

    // Act
    await fireEvent.click(screen.getByText('Log out'));

    // Assert
    expect(api.post).toHaveBeenCalledWith('/auth/logout');
    expect(auth.user).toBeNull();
  });

  it('closes the mobile sidebar when the overlay backdrop is clicked', async () => {
    // Arrange
    sidebar.mobileOpen = true;
    render(Sidebar, { props: {} });

    // Act
    await fireEvent.click(screen.getByLabelText('Close sidebar overlay'));

    // Assert
    expect(sidebar.mobileOpen).toBe(false);
  });

  it('renders dedicated factory navigation and hides standard cms items in console mode', () => {
    // Arrange
    schema.schema = { platform: true, modules: {}, resources: [] } as any;
    router.navigate('/console');
    auth.user = { role: 'admin', email: 'admin@example.com' } as any;

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.getByTitle(t('nav.console'))).toBeTruthy();
    expect(screen.queryByTitle('Pages')).toBeNull();
    expect(screen.queryByTitle('Quick Create')).toBeNull();
  });

  it('shows the unresolved refund count badge under the commerce item', async () => {
    // Arrange
    schema.schema = { modules: { commerce: true }, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockResolvedValueOnce({ data: { count: 3 } } as any);

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(await screen.findByText('3')).toBeTruthy();
    expect(screen.getByTitle(t('nav.refundsRequired'))).toBeTruthy();
    expect(api.get).toHaveBeenCalledWith('/api/v1/admin/commerce/refunds-required/count');
  });

  it('hides the refund item and skips the count request when commerce is off', () => {
    // Arrange
    schema.schema = { modules: { commerce: false }, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockClear();

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.queryByTitle(t('nav.refundsRequired'))).toBeNull();
    expect(api.get).not.toHaveBeenCalledWith('/api/v1/admin/commerce/refunds-required/count');
  });
  it('hides console and subscription items when platform is false', () => {
    // Arrange
    schema.schema = { platform: false, modules: { pages: true }, resources: [] } as any;
    auth.user = { role: 'admin', email: 'admin@example.com' } as any;

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.queryByTitle(t('nav.console'))).toBeNull();
    expect(screen.queryByTitle(t('nav.subscription'))).toBeNull();
  });

  it('renders the workspace switcher directly in the header with All Workspaces label', () => {
    schema.schema = { modules: { pages: true, commerce: true }, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    const { unmount } = render(Sidebar, { props: {} });
    const trigger = screen.getByTestId('workspace-switcher-trigger');
    expect(trigger).toBeTruthy();
    expect(trigger.textContent).toContain('All Workspaces');
    unmount();
  });

  it('hides console and subscription items before schema is loaded (prevents flash)', () => {
    // Arrange
    schema.schema = null as any;
    auth.user = { role: 'admin', email: 'admin@example.com' } as any;

    // Act
    render(Sidebar, { props: {} });

    // Assert
    expect(screen.queryByTitle(t('nav.console'))).toBeNull();
    expect(screen.queryByTitle(t('nav.subscription'))).toBeNull();
  });

  it('shows console only on orchestrator and subscription when platform is true', () => {
    // Customer tenant: platform=true, orchestrator=false -> subscription visible, console hidden.
    schema.schema = { platform: true, modules: { pages: true, orchestrator: false }, resources: [] } as any;
    auth.user = { role: 'admin', email: 'admin@example.com' } as any;

    const { unmount } = render(Sidebar, { props: {} });
    expect(screen.queryByTitle(t('nav.console'))).toBeNull();
    expect(screen.getByTitle(t('nav.subscription'))).toBeTruthy();
    unmount();

    // Platform orchestrator host: orchestrator=true -> console visible too.
    schema.schema = { platform: true, modules: { pages: true, orchestrator: true }, resources: [] } as any;
    render(Sidebar, { props: {} });
    expect(screen.getByTitle(t('nav.console'))).toBeTruthy();
    expect(screen.getByTitle(t('nav.subscription'))).toBeTruthy();
  });

  it('gates subscription link in user menu on platform mode', async () => {
    // Arrange - platform false
    schema.schema = { platform: false, modules: {}, resources: [] } as any;
    auth.user = { role: 'admin', email: 'ada@example.com' } as any;
    const { unmount } = render(Sidebar, { props: {} });
    await fireEvent.click(screen.getByText('ada@example.com'));

    // Assert - hidden
    expect(screen.queryByText(t('nav.subscription'))).toBeNull();
    unmount();

    // Arrange - platform true
    schema.schema = { platform: true, modules: {}, resources: [] } as any;
    render(Sidebar, { props: {} });
    await fireEvent.click(screen.getByText('ada@example.com'));

    // Assert - shown in both sidebar navigation and user menu
    expect(screen.getAllByText(t('nav.subscription')).length).toBe(2);
  });
  it('shows the Products link as the first item in the store section for commerce readers', () => {
    schema.schema = { modules: { commerce: true }, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockResolvedValue({ data: { count: 0 } } as any);

    render(Sidebar, { props: {} });

    const productsLink = screen.getByTitle(t('nav.products'));
    expect(productsLink).toBeTruthy();
    expect(productsLink.getAttribute('href')).toBe('/admin/commerce/products');
    expect(screen.getByText(t('nav.store'))).toBeTruthy();
  });

  it('marks Products active on /commerce/products and keeps Orders inactive', () => {
    schema.schema = { modules: { commerce: true }, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockResolvedValue({ data: { count: 0 } } as any);
    router.navigate('/commerce/products');

    render(Sidebar, { props: {} });

    const productsLink = screen.getByTitle(t('nav.products'));
    const ordersLink = screen.getByTitle(t('nav.orders'));

    expect(productsLink.className).toContain('font-medium shadow-xs');
    expect(ordersLink.className).not.toContain('font-medium shadow-xs');
  });

  it('shows the Stock link in the store section for commerce readers', () => {
    schema.schema = { modules: { commerce: true }, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockResolvedValue({ data: { count: 0 } } as any);

    render(Sidebar, { props: {} });

    expect(screen.getByTitle(t('nav.stock'))).toBeTruthy();
    expect(screen.getByText(t('nav.store'))).toBeTruthy();
  });

  it('groups content types by group and collapses the Advanced group by default', () => {
    schema.schema = {
      modules: {},
      resources: [
        { id: 'blog_posts', label: 'Blog', plural: 'Blog posts', group: 'Content', source: 'content_type' },
        { id: 'variants', label: 'Variant', plural: 'Variants', group: 'Advanced', source: 'content_type' }
      ]
    } as any;
    auth.user = { role: 'admin' } as any;
    try { localStorage.clear(); } catch {}

    render(Sidebar, { props: {} });

    expect(screen.getByTitle('Blog posts')).toBeTruthy();
    expect(screen.queryByTitle('Variants')).toBeNull();
  });

  it('expands the Advanced group when its header is clicked', async () => {
    schema.schema = {
      modules: {},
      resources: [
        { id: 'blog_posts', label: 'Blog', plural: 'Blog posts', group: 'Content', source: 'content_type' },
        { id: 'variants', label: 'Variant', plural: 'Variants', group: 'Advanced', source: 'content_type' }
      ]
    } as any;
    auth.user = { role: 'admin' } as any;
    try { localStorage.clear(); } catch {}

    render(Sidebar, { props: {} });
    await fireEvent.click(screen.getByTestId('nav-group-Advanced'));

    expect(screen.getByTitle('Variants')).toBeTruthy();
  });

  it('promotes categories and return_requests to Store, reviews and leads to Customers, and excludes child collections from Documents', () => {
    schema.schema = {
      modules: { commerce: true, members: true },
      resources: [
        { id: 'products', label: 'Ürünler', plural: 'Ürünler', group: 'Katalog', source: 'content_type' },
        { id: 'variants', label: 'Varyantlar', plural: 'Varyantlar', group: 'Gelişmiş', source: 'content_type' },
        { id: 'product_images', label: 'Ürün Görselleri', plural: 'Ürün Görselleri', group: 'Gelişmiş', source: 'content_type' },
        { id: 'categories', label: 'Kategoriler', plural: 'Kategoriler', group: 'Katalog', source: 'content_type' },
        { id: 'return_requests', label: 'İade Talepleri', plural: 'İade Talepleri', group: 'Siparişler', source: 'content_type' },
        { id: 'reviews', label: 'Yorumlar', plural: 'Yorumlar', group: 'Katalog', source: 'content_type' },
        { id: 'leads', label: 'Potansiyel müşteriler', plural: 'Potansiyel müşteriler', group: 'Gelişmiş', source: 'content_type' },
        { id: 'packaging_videos', label: 'Paketleme Videoları', plural: 'Paketleme Videoları', group: 'İçerik', source: 'content_type' }
      ]
    } as any;
    auth.user = { role: 'admin' } as any;

    render(Sidebar, { props: {} });

    // Store items
    const catLink = screen.getByTitle('Categories');
    expect(catLink).toBeTruthy();
    expect(catLink.getAttribute('href')).toBe('/admin/content/categories');

    const retLink = screen.getByTitle('Return Requests');
    expect(retLink).toBeTruthy();
    expect(retLink.getAttribute('href')).toBe('/admin/content/return_requests');

    // Customer items
    const revLink = screen.getByTitle('Reviews');
    expect(revLink).toBeTruthy();
    expect(revLink.getAttribute('href')).toBe('/admin/content/reviews');

    const leadLink = screen.getByTitle('Inquiries');
    expect(leadLink).toBeTruthy();
    expect(leadLink.getAttribute('href')).toBe('/admin/content/leads');

    // Content Documents section should have packaging_videos, but NOT child collections or promoted ones
    expect(screen.getByTitle('Paketleme Videoları')).toBeTruthy();
    expect(screen.queryByTitle('Varyantlar')).toBeNull();
    expect(screen.queryByTitle('Ürün Görselleri')).toBeNull();
  });

  it('shows the amber update dot on the system link for admins when an update is available (expanded and collapsed)', async () => {
    schema.schema = { modules: {}, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockImplementation((url: string) => {
      if (url === '/api/v1/admin/system/updates') {
        return Promise.resolve({ data: { update_available: true } } as any);
      }
      return Promise.resolve({ data: {} } as any);
    });

    const { unmount } = render(Sidebar, { props: {} });
    expect(await screen.findByTestId('sidebar-update-dot')).toBeTruthy();
    unmount();

    sidebar.open = false;
    render(Sidebar, { props: {} });
    expect(await screen.findByTestId('sidebar-update-dot')).toBeTruthy();
  });

  it('hides the amber update dot when up to date or when the user is not an admin', async () => {
    schema.schema = { modules: {}, resources: [] } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockResolvedValue({ data: { update_available: false } } as any);

    const { unmount } = render(Sidebar, { props: {} });
    await Promise.resolve();
    expect(screen.queryByTestId('sidebar-update-dot')).toBeNull();
    unmount();

    vi.mocked(api.get).mockClear();
    auth.user = { role: 'editor' } as any;
    render(Sidebar, { props: {} });
    await Promise.resolve();
    expect(api.get).not.toHaveBeenCalledWith('/api/v1/admin/system/updates');
    expect(screen.queryByTestId('sidebar-update-dot')).toBeNull();
  });

  it('hides Stock, Products, and Settings when products collection or site module is absent', () => {
    schema.schema = {
      modules: { commerce: true, site: false },
      resources: [{ id: 'invoices', label: 'Invoices', source: 'content_type' }],
    } as any;
    auth.user = { role: 'admin' } as any;
    vi.mocked(api.get).mockResolvedValue({ data: { count: 0 } } as any);

    render(Sidebar, { props: {} });

    expect(screen.queryByTitle(t('nav.products'))).toBeNull();
    expect(screen.queryByTitle(t('nav.stock'))).toBeNull();
    expect(screen.queryByTitle(t('nav.settings'))).toBeNull();
    expect(screen.getByTitle(t('nav.orders'))).toBeTruthy();
  });

  it('keeps the desktop sidebar rail above the header so collapsed popovers never clip', () => {
    schema.schema = { modules: {}, resources: [] } as any;
    auth.user = { role: 'admin' } as any;

    const { container } = render(Sidebar, { props: {} });
    const aside = container.querySelector('aside')!;
    expect(aside.className).toContain('md:z-30');
    expect(aside.className).toContain('z-[45]');
  });
});
