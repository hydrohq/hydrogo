// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import WorkspaceSwitcher from './WorkspaceSwitcher.svelte';

describe('WorkspaceSwitcher', () => {
  const workspaces = [
    { id: 'cms', label: 'CMS', app_mode: false, default_route: '/dashboard', show_system: true },
    { id: 'erp', label: 'ERP', app_mode: true, default_route: '/content/invoices', show_system: false },
  ];

  it('opens menu and calls onselect when switching workspace', async () => {
    const onselect = vi.fn();
    const { unmount } = render(WorkspaceSwitcher, {
      props: { workspaces, activeId: 'cms', onselect },
    });

    await fireEvent.click(screen.getByTestId('workspace-switcher-trigger'));

    const cmsBtn = screen.getByRole('menuitemradio', { name: /CMS/ });
    const erpBtn = screen.getByRole('menuitemradio', { name: /ERP/ });
    expect(cmsBtn.getAttribute('aria-checked')).toBe('true');
    expect(erpBtn.getAttribute('aria-checked')).toBe('false');

    await fireEvent.click(erpBtn);
    expect(onselect).toHaveBeenCalledWith(workspaces[1]);
    unmount();
  });

  it('names the active workspace in the trigger and returns focus on Escape', async () => {
    const { unmount } = render(WorkspaceSwitcher, {
      props: { workspaces, activeId: 'cms', onselect: vi.fn() },
    });
    const trigger = screen.getByTestId('workspace-switcher-trigger');
    expect(trigger.getAttribute('aria-label')).toContain('CMS');

    await fireEvent.click(trigger);
    expect(screen.getByRole('menu')).toBeTruthy();
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(trigger);
    unmount();
  });

  it('renders nothing when fewer than 2 workspaces exist', () => {
    const { unmount } = render(WorkspaceSwitcher, {
      props: { workspaces: [workspaces[0]], activeId: 'cms', onselect: vi.fn() },
    });
    expect(screen.queryByTestId('workspace-switcher-trigger')).toBeNull();
    unmount();
  });
});
