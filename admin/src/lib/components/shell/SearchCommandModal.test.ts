// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { router } from '$lib/router.svelte';
import { schema } from '$lib/stores/schema.svelte';
import SearchCommandModal from './SearchCommandModal.svelte';

vi.mock('$lib/api/client', () => ({
  api: { get: vi.fn().mockResolvedValue({ data: [] }) },
}));

describe('SearchCommandModal', () => {
  afterEach(() => {
    vi.clearAllMocks();
    schema.schema = null as any;
  });

  it('renders nothing when closed', () => {
    // Arrange & Act
    const { container } = render(SearchCommandModal, { props: { open: false, onclose: vi.fn() } });

    // Assert
    expect(container.querySelector('[role="dialog"]')).toBeNull();
  });

  it('lists the static nav items when open with no query', () => {
    // Arrange & Act
    render(SearchCommandModal, { props: { open: true, onclose: vi.fn() } });

    // Assert
    expect(screen.getByText('Dashboard')).toBeTruthy();
    expect(screen.getByText('Pages')).toBeTruthy();
  });

  it('filters items by the typed query', async () => {
    // Arrange
    render(SearchCommandModal, { props: { open: true, onclose: vi.fn() } });
    const input = screen.getByPlaceholderText(/search/i) as HTMLInputElement;

    // Act
    await fireEvent.input(input, { target: { value: 'dashboard' } });

    // Assert
    expect(screen.getByText('Dashboard')).toBeTruthy();
    expect(screen.queryByText('Pages')).toBeNull();
  });

  it('shows a no-results message when nothing matches', async () => {
    // Arrange
    render(SearchCommandModal, { props: { open: true, onclose: vi.fn() } });
    const input = screen.getByPlaceholderText(/search/i) as HTMLInputElement;

    // Act
    await fireEvent.input(input, { target: { value: 'zzzznothingmatchesz' } });

    // Assert
    expect(screen.queryByText('Dashboard')).toBeNull();
  });

  it('navigates to the clicked item and closes', async () => {
    // Arrange
    const onclose = vi.fn();
    render(SearchCommandModal, { props: { open: true, onclose } });

    // Act
    await fireEvent.click(screen.getByText('Pages'));

    // Assert
    expect(router.path).toBe('/pages');
    expect(onclose).toHaveBeenCalledOnce();
  });

  it('closes on Escape', async () => {
    // Arrange
    const onclose = vi.fn();
    render(SearchCommandModal, { props: { open: true, onclose } });

    // Act
    await fireEvent.keyDown(window, { key: 'Escape' });

    // Assert
    expect(onclose).toHaveBeenCalledOnce();
  });

  it('includes a collection from the schema in the results', () => {
    // Arrange
    schema.schema = { modules: {}, resources: [{ id: 'faq', label: 'FAQ', plural: 'FAQs', source: 'content_type' }] } as any;

    // Act
    render(SearchCommandModal, { props: { open: true, onclose: vi.fn() } });

    // Assert
    expect(screen.getByText('FAQs')).toBeTruthy();
  });

  it('uses /commerce/discount-codes, skips products API when products is absent, hides disabled site, and shows localized dashboards', async () => {
    schema.schema = {
      modules: { commerce: true, site: false, workflows: true, ledger: true },
      resources: [
        { id: 'invoices', label: 'Faturalar', plural: 'Faturalar', labels: { en: 'Invoices', tr: 'Faturalar' }, source: 'content_type' },
      ],
      app_shell: {
        app_mode: false,
        show_system: true,
        has_sidebar_data: true,
        dashboards: [
          { id: 'operations', title: 'Operasyon & Finans Özeti', titles: { en: 'Operations & Finance Overview', tr: 'Operasyon & Finans Özeti' }, description: 'Live metrics', path: '/dashboards/operations', widget_count: 5 },
        ],
      },
    } as any;

    render(SearchCommandModal, { props: { open: true, onclose: vi.fn() } });

    expect(screen.queryByText('Products')).toBeNull();
    expect(screen.queryByText('Stock')).toBeNull();
    expect(screen.queryByText('New Product')).toBeNull();
    expect(screen.queryByText('Site Settings')).toBeNull();
    expect(screen.getByText('Invoices')).toBeTruthy();
    expect(screen.getByText('Operations & Finance Overview')).toBeTruthy();
    expect(screen.getByText('Approvals')).toBeTruthy();
    expect(screen.getByText('Ledger')).toBeTruthy();

    await fireEvent.click(screen.getAllByText('Discount Codes')[0]);
    expect(router.path).toBe('/commerce/discount-codes');

    const input = screen.getByPlaceholderText(/search/i) as HTMLInputElement;
    await fireEvent.input(input, { target: { value: 'Marmara' } });
    await new Promise((r) => setTimeout(r, 320));
    const calledUrls = vi.mocked(api.get).mock.calls.map((c) => String(c[0]));
    expect(calledUrls.some((u) => u.includes('/api/v1/admin/content/products'))).toBe(false);
  });

  it('filters results by category chips cleanly', async () => {
    schema.schema = {
      modules: { commerce: true, workflows: true },
      resources: [
        { id: 'invoices', label: 'Invoices', plural: 'Invoices', source: 'content_type' },
      ],
    } as any;

    render(SearchCommandModal, { props: { open: true, onclose: vi.fn() } });

    expect(screen.getByText('Dashboard')).toBeTruthy();
    expect(screen.getByText('Invoices')).toBeTruthy();

    // Switch to Collections chip
    await fireEvent.click(screen.getByTestId('search-chip-collections'));
    expect(screen.getByText('Invoices')).toBeTruthy();
    expect(screen.queryByText('Dashboard')).toBeNull();

    // Switch to Settings chip
    await fireEvent.click(screen.getByTestId('search-chip-settings'));
    expect(screen.getByText('Workflows')).toBeTruthy();
    expect(screen.queryByText('Invoices')).toBeNull();
  });
});
