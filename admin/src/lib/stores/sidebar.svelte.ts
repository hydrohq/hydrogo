class SidebarState {
  open = $state(true);
  mobileOpen = $state(false);
  private userToggled = false;
  private lastPreset = '';

  toggle() {
    this.userToggled = true;
    this.open = !this.open;
  }

  toggleMobile() {
    this.mobileOpen = !this.mobileOpen;
  }

  closeMobile() {
    this.mobileOpen = false;
  }

  /** Applies preset default collapse state unless the user manually toggled the rail. */
  applyPresetDefault(preset?: string) {
    const normalized = (preset || '').trim().toLowerCase();
    if (normalized === this.lastPreset) return;
    this.lastPreset = normalized;
    if (this.userToggled) return;
    if (normalized === 'minimal-rail') {
      this.open = false;
    } else if (normalized === 'default' || normalized === 'soft-app') {
      this.open = true;
    }
  }
}

export const sidebar = new SidebarState();
