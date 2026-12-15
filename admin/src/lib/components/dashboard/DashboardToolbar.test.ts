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
    const trigger = screen.getByTestId('dashboard-tab-options');
    const tab = screen.getByRole('tab', { name: /Overview|Genel/i });
    expect(tab.contains(trigger)).toBe(false);

    await fireEvent.click(trigger);
    await tick();
    const menu = screen.getByRole('menu');
    expect(menu.closest('[role="tablist"]')).toBeNull();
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

  it('shows a custom name for a renamed built-in tab', () => {
    const tabs = defaultTabs();
    tabs[0] = { ...tabs[0], name: 'Satış Panosu' };
    const { unmount } = renderToolbar({ tabs });
    expect(screen.getAllByRole('tab')[0].textContent).toContain('Satış Panosu');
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
    unmount();
  });
});
