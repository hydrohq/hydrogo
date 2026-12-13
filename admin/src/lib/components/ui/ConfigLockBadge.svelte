<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';

  // Marks a field whose value is fixed above the database by config.yaml or the
  // environment. The value still shows, so the screen matches what the running
  // process uses, but the input is read-only and the badge names the tier.
  interface Props {
    source?: string;
    class?: string;
  }

  let { source = 'config.yaml', class: className = '' }: Props = $props();

  const label = $derived(source === 'env' ? 'HYDRO_SITE_SETTINGS' : 'config.yaml');
</script>

<span
  class="inline-flex items-center gap-1 rounded-full border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-400 {className}"
  title={t('site.lock.help')}
>
  <svg class="size-2.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" aria-hidden="true">
    <rect x="4" y="11" width="16" height="10" rx="2"></rect>
    <path d="M8 11V7a4 4 0 0 1 8 0v4"></path>
  </svg>
  {label}
</span>
