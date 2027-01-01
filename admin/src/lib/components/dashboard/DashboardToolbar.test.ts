// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import DashboardToolbar from './DashboardToolbar.svelte';
import { buildDefaultDashboardTabs, type DashboardContextFlags, type DashboardTabConfig } from '$lib/stores/dashboardLayout.svelte';

const FLAGS: DashboardContextFlags = {
  hasCommerce: true,
  hasWorkflows: true,
  hasInvoices: true,
  hasPages: true,
  hasNews: true,
  hasOverviewStats: true,
  canViewAudit: true,
};

function defaultTabs(): DashboardTabConfig[] {
  return buildDefaultDashboardTabs(FLAGS);
}

function renderToolbar(overrides: Partial<Record<string, unknown>> = {}) {
  const props = {
    tabs: defaultTabs(),
    activeTabId: 'overview',
    editMode: false,
    onSelectTab: vi.fn(),
    onAddTab: vi.fn(),
    onRenameTab: vi.fn(),
    onDuplicateTab: vi.fn(),
    onDeleteTab: vi.fn(),
    onResetAll: vi.fn(),
    onToggleEdit: vi.fn(),
    onOpenAddCard: vi.fn(),
    ...overrides,
  };
  return { props, ...render(DashboardToolbar, { props }) };
}

describe('DashboardToolbar', () => {
  it('opens the tab menu outside the horizontal scroller and handles rename and Escape', async () => {
    const { props, unmount } = renderToolbar();
    const nav = screen.getByRole('navigation');
    const trigger = screen.getByTestId('dashboard-tab-options');
    const tab = screen.getByRole('button', { name: /Overview|Genel/i });
    expect(nav.querySelector('[role="tablist"]')).toBeNull();
    expect(tab.getAttribute('aria-current')).toBe('page');
    expect(tab.contains(trigger)).toBe(false);

    await fireEvent.click(trigger);
    await tick();
    const menu = screen.getByRole('menu');
    expect(menu.closest('nav')).toBeNull();
    expect(menu.className).toContain('fixed');
    expect(document.activeElement).toBe(menu.querySelector('[role="menuitem"]'));

    await fireEvent.keyDown(window, { key: 'Escape' });
    await tick();
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(trigger);

    await fireEvent.click(trigger);
    await tick();
    await fireEvent.click(screen.getAllByRole('menuitem')[0]);
    await tick();
    const input = screen.getByRole('textbox');
    await fireEvent.input(input, { target: { value: 'Satış Panosu' } });
    await fireEvent.submit(input.closest('form')!);
    expect(props.onRenameTab).toHaveBeenCalledWith('overview', 'Satış Panosu');
    unmount();
  });

  it('does not persist a built-in rename when the label was left unchanged', async () => {
    const { props, unmount } = renderToolbar();
    await fireEvent.click(screen.getByTestId('dashboard-tab-options'));
    await tick();
    await fireEvent.click(screen.getAllByRole('menuitem')[0]);
    await tick();
    const input = screen.getByRole('textbox');
    await fireEvent.submit(input.closest('form')!);
    expect(props.onRenameTab).not.toHaveBeenCalled();
    unmount();
  });

  it('shows a custom name for a renamed built-in tab', () => {
    const tabs = defaultTabs();
    tabs[0] = { ...tabs[0], name: 'Satış Panosu' };
    const { container, unmount } = renderToolbar({ tabs });
    const firstTab = container.querySelector('[data-dashboard-tab]');
    expect(firstTab?.textContent).toContain('Satış Panosu');
    expect(firstTab?.getAttribute('aria-current')).toBe('page');
    unmount();
  });

  it('asks for confirmation before resetting all dashboards', async () => {
    const { props, unmount } = renderToolbar();
    await fireEvent.click(screen.getByTestId('dashboard-tab-options'));
    await tick();
    await fireEvent.click(screen.getAllByRole('menuitem')[2]);
    await tick();
    const dialog = screen.getByRole('dialog');
    expect(dialog).toBeTruthy();
    expect(props.onResetAll).not.toHaveBeenCalled();

    await fireEvent.keyDown(window, { key: 'Escape' });
    await tick();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(props.onResetAll).not.toHaveBeenCalled();

    await fireEvent.click(screen.getByTestId('dashboard-tab-options'));
    await tick();
    await fireEvent.click(screen.getAllByRole('menuitem')[2]);
    await tick();
    const buttons = screen.getByRole('dialog').querySelectorAll('button');
    await fireEvent.click(buttons[buttons.length - 1]);
    expect(props.onResetAll).toHaveBeenCalledOnce();
    await tick();
    expect(document.activeElement).toBe(screen.getByTestId('dashboard-tab-options'));
    unmount();
  });

  it('repositions the open menu when an inner scroll container scrolls', async () => {
    const { unmount } = renderToolbar();
    const trigger = screen.getByTestId('dashboard-tab-options');
    let top = 100;
    trigger.getBoundingClientRect = () => ({
      left: 50, top, right: 100, bottom: top + 24, width: 50, height: 24, x: 50, y: top, toJSON: () => ({}),
    }) as DOMRect;
    await fireEvent.click(trigger);
    await tick();
    const menu = screen.getByRole('menu');
    expect(menu.style.top).toBe('130px');

    const scroller = document.createElement('div');
    document.body.appendChild(scroller);
    top = 240;
    scroller.dispatchEvent(new Event('scroll'));
    await tick();
    expect(menu.style.top).toBe('270px');

    top = -64;
    scroller.dispatchEvent(new Event('scroll'));
    await tick();
    expect(menu.style.top).toBe('8px');
    scroller.remove();
    unmount();
  });

  it('keeps Shift+Tab inside the dialog when its container itself has focus', async () => {
    const { unmount } = renderToolbar();
    await fireEvent.click(screen.getByTestId('dashboard-tab-options'));
    await tick();
    await fireEvent.click(screen.getAllByRole('menuitem')[2]);
    await tick();
    const dialog = screen.getByRole('dialog');
    dialog.focus();
    expect(document.activeElement).toBe(dialog);
    await fireEvent.keyDown(dialog, { key: 'Tab', shiftKey: true });
    const buttons = dialog.querySelectorAll('button');
    expect(document.activeElement).toBe(buttons[buttons.length - 1]);
    unmount();
  });
});
