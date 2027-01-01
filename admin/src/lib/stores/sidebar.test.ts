import { describe, expect, it } from 'vitest';
import { sidebar } from './sidebar.svelte';

describe('sidebar store', () => {
  it('applies preset defaults until user toggles manually', () => {
    sidebar.applyPresetDefault('minimal-rail');
    expect(sidebar.open).toBe(false);
    sidebar.applyPresetDefault('soft-app');
    expect(sidebar.open).toBe(true);

    sidebar.toggle();
    expect(sidebar.open).toBe(false);
    // Subsequent preset change must not override manual toggle.
    sidebar.applyPresetDefault('default');
    expect(sidebar.open).toBe(false);

    sidebar.toggleMobile();
    expect(sidebar.mobileOpen).toBe(true);
    sidebar.closeMobile();
    expect(sidebar.mobileOpen).toBe(false);
  });
});
