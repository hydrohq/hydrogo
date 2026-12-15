// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import AddCardDrawer from './AddCardDrawer.svelte';

function renderDrawer(overrides: Partial<Record<string, unknown>> = {}) {
  const props = {
    open: true,
    tabName: 'Overview',
    activeCardIds: new Set<string>(),
    availableIds: new Set(['kpi_members_visitors', 'kpi_runtime_requests', 'chart_traffic_trend']),
    onClose: vi.fn(),
    onAdd: vi.fn(),
    ...overrides,
  };
  return { props, ...render(AddCardDrawer, { props }) };
}

describe('AddCardDrawer', () => {
  it('focuses search on open, closes on Escape, and returns focus to the opener when closed', async () => {
    const opener = document.createElement('button');
    document.body.appendChild(opener);
    opener.focus();
    const { props, rerender, unmount } = renderDrawer();
    await tick();
    const search = screen.getByRole('searchbox');
    expect(document.activeElement).toBe(search);

    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(props.onClose).toHaveBeenCalledOnce();

    await rerender({ ...props, open: false });
    await tick();
    await tick();
    expect(document.activeElement).toBe(opener);
    unmount();
    opener.remove();
  });

  it('traps Tab focus inside the drawer panel', async () => {
    const { unmount } = renderDrawer();
    await tick();
    const panel = document.querySelector('aside')!;
    const focusable = Array.from(panel.querySelectorAll<HTMLElement>('button, input')).filter((el) => !el.hasAttribute('disabled'));
    const last = focusable[focusable.length - 1];
    last.focus();
    await fireEvent.keyDown(last, { key: 'Tab' });
    expect(panel.contains(document.activeElement)).toBe(true);
    expect(document.activeElement).toBe(focusable[0]);
    unmount();
  });
});
