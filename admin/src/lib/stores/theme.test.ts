// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';

describe('theme store', () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.classList.remove('dark');
    vi.stubGlobal('matchMedia', vi.fn().mockImplementation(() => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })));
  });

  it('switches themes, toggles dark mode, and honors forcedLight', async () => {
    const { theme } = await import('./theme.svelte');
    theme.setForcedLight(false);
    theme.setTheme('dark');
    expect(theme.current).toBe('dark');
    expect(theme.isDark).toBe(true);
    expect(document.documentElement.classList.contains('dark')).toBe(true);

    theme.toggle();
    expect(theme.current).toBe('light');
    expect(theme.isDark).toBe(false);
    expect(document.documentElement.classList.contains('dark')).toBe(false);

    theme.toggle();
    expect(theme.isDark).toBe(true);

    theme.setForcedLight(true);
    expect(theme.isDark).toBe(false);
    theme.setTheme('dark');
    expect(theme.isDark).toBe(false);
    theme.toggle();
    expect(theme.isDark).toBe(false);
    theme.setForcedLight(false);
  });
});
