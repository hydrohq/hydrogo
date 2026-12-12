// Applies the saved colour scheme before first paint unless force_light is active.
// External (not inline) so the admin CSP can stay at script-src 'self'.
(function () {
  try {
    var forceLight =
      document.documentElement.dataset.adminForceLight === 'true' ||
      !!document.querySelector('meta[name="hydro-theme-force-light"][content="true"]');
    if (forceLight) {
      document.documentElement.classList.remove('dark');
      return;
    }
    var t = localStorage.getItem('hydrogo-theme') || 'system';
    var d = t === 'dark' || (t === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches);
    if (d) document.documentElement.classList.add('dark');
  } catch (e) {}
})();
