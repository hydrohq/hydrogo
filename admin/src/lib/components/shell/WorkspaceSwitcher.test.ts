// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import WorkspaceSwitcher from './WorkspaceSwitcher.svelte';

describe('WorkspaceSwitcher', () => {
  const workspaces = [
    { id: 'cms', label: 'CMS', app_mode: false, default_route: '/dashboard', show_system: true },
    { id: 'erp', label: 'ERP', app_mode: true, default_route: '/content/invoices', show_system: false },
  ];

  it('renders workspaces and calls onselect when switching', async () => {
    const onselect = vi.fn();
    render(WorkspaceSwitcher, {
      props: { workspaces, activeId: 'cms', onselect },
    });

    const cmsBtn = screen.getByText('CMS');
    const erpBtn = screen.getByText('ERP');
    expect(cmsBtn.getAttribute('aria-pressed')).toBe('true');
    expect(erpBtn.getAttribute('aria-pressed')).toBe('false');

    await fireEvent.click(erpBtn);
    expect(onselect).toHaveBeenCalledWith(workspaces[1]);
  });

  it('renders nothing when fewer than 2 workspaces exist', () => {
    render(WorkspaceSwitcher, {
      props: { workspaces: [workspaces[0]], activeId: 'cms', onselect: vi.fn() },
    });
    expect(screen.queryByText('CMS')).toBeNull();
  });
});
