export type Theme = 'light' | 'dark' | 'system';

class ThemeState {
  current = $state<Theme>('system');
  isDark = $state(false);
  forcedLight = $state(false);

  constructor() {
    if (typeof window !== 'undefined') {
      const metaForced =
        typeof document !== 'undefined' &&
        (document.documentElement.dataset.adminForceLight === 'true' ||
          document.querySelector('meta[name="hydro-theme-force-light"]')?.getAttribute('content') === 'true');
      this.forcedLight = metaForced;
      const saved = (localStorage.getItem('hydrogo-theme') as Theme) || 'system';
      this.current = saved;
      this.apply(saved);

      window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
        if (this.current === 'system') {
          this.apply('system');
        }
      });
    }
  }

  setForcedLight(forced: boolean) {
    this.forcedLight = forced;
    if (typeof window !== 'undefined') {
      this.apply(this.current);
    }
  }

  setTheme(newTheme: Theme) {
    if (this.forcedLight && newTheme === 'dark') {
      return;
    }
    this.current = newTheme;
    if (typeof window !== 'undefined') {
      localStorage.setItem('hydrogo-theme', newTheme);
      this.apply(newTheme);
    }
  }

  toggle() {
    if (this.forcedLight) {
      return;
    }
    if (this.isDark) {
      this.setTheme('light');
    } else {
      this.setTheme('dark');
    }
  }

  private apply(t: Theme) {
    if (typeof window === 'undefined') return;

    let dark = false;
    if (!this.forcedLight) {
      if (t === 'dark') {
        dark = true;
      } else if (t === 'light') {
        dark = false;
      } else {
        dark = window.matchMedia('(prefers-color-scheme: dark)').matches;
      }
    }

    this.isDark = dark;
    if (dark) {
      document.documentElement.classList.add('dark');
    } else {
      document.documentElement.classList.remove('dark');
    }
  }
}

export const theme = new ThemeState();
