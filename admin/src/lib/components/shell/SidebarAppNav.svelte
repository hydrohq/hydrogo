<script lang="ts">
  import type { AdminAppSidebarGroup, AdminBadge } from '$lib/api/types';
  import { sidebar } from '$lib/stores/sidebar.svelte';
  import { sidebarData } from '$lib/stores/sidebarData.svelte';
  import { getNavIconShapes } from './navIcons';

  interface Props {
    groups: AdminAppSidebarGroup[];
    isActive: (target: string) => boolean;
    handleNavigate: (path: string) => void;
    isGroupCollapsed?: (name: string) => boolean;
    toggleGroup?: (name: string) => void;
  }

  let {
    groups,
    isActive,
    handleNavigate,
    isGroupCollapsed = () => false,
    toggleGroup = () => {},
  }: Props = $props();

  function badgeClass(tone?: AdminBadge['tone']): string {
    switch ((tone || '').toLowerCase()) {
      case 'info':
        return 'bg-sky-500/12 text-sky-700 dark:text-sky-300 border-sky-500/25';
      case 'warning':
        return 'bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/30';
      case 'danger':
        return 'bg-destructive/12 text-destructive border-destructive/25';
      case 'success':
        return 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 border-emerald-500/25';
      default:
        return 'bg-muted text-muted-foreground border-border';
    }
  }

  function dotClass(tone?: AdminBadge['tone']): string {
    switch ((tone || '').toLowerCase()) {
      case 'warning':
        return 'bg-amber-500';
      case 'danger':
        return 'bg-destructive';
      case 'success':
        return 'bg-emerald-500';
      case 'info':
        return 'bg-sky-500';
      default:
        return 'bg-primary';
    }
  }

  function formatBadgeLabel(badge: AdminBadge): string {
    if (badge.text && badge.text.trim()) return badge.text.trim();
    return String(badge.count ?? 0);
  }
</script>

{#each groups as group (group.id || group.label)}
  {@const collapsed = sidebar.open && Boolean(group.collapsible) && isGroupCollapsed(`app_${group.id || group.label}`)}
  <div class="mt-3 first:mt-1 flex flex-col gap-0.5" data-testid="sidebar-app-group-{group.id || group.label}">
    {#if sidebar.open && group.label}
      {#if group.collapsible}
        <button
          type="button"
          onclick={() => toggleGroup(`app_${group.id || group.label}`)}
          aria-expanded={!collapsed}
          class="flex h-7 items-center justify-between px-2.5 text-left text-[11px] font-medium tracking-wide text-sidebar-foreground/60 hover:text-sidebar-foreground transition-colors cursor-pointer"
        >
          <span class="truncate">{group.label}</span>
          <svg class="size-3.5 transition-transform duration-150 {collapsed ? '-rotate-90' : ''}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
            <polyline points="6 9 12 15 18 9"></polyline>
          </svg>
        </button>
      {:else}
        <div class="flex h-7 items-center px-2.5 text-[11px] font-medium tracking-wide text-sidebar-foreground/60">
          <span class="truncate">{group.label}</span>
        </div>
      {/if}
    {/if}

    {#if !sidebar.open || !collapsed}
      <div class="flex flex-col gap-0.5">
        {#each group.items as item (item.id || item.path)}
          {@const active = isActive(item.path)}
          {@const badge = sidebarData.badgeFor(item.badge_key)}
          {@const shapes = getNavIconShapes(item.icon)}
          <a
            href="/admin{item.path.startsWith('/') ? item.path : `/${item.path}`}"
            onclick={() => handleNavigate(item.path)}
            class="flex h-8.5 items-center gap-2.5 rounded-lg px-2.5 text-sm transition-colors duration-150 {active ? 'bg-sidebar-accent text-sidebar-accent-foreground font-medium shadow-xs' : 'text-sidebar-foreground/75 hover:bg-sidebar-accent/70 hover:text-sidebar-accent-foreground'} {sidebar.open ? '' : 'justify-center px-0'}"
            title={item.label}
          >
            <span class="relative shrink-0">
              <svg class="size-4 shrink-0 text-sidebar-foreground/70" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
                {#each shapes as s}
                  {#if s.tag === 'path'}
                    <path d={s.d}></path>
                  {:else if s.tag === 'rect'}
                    <rect x={s.x} y={s.y} width={s.width} height={s.height} rx={s.rx}></rect>
                  {:else if s.tag === 'circle'}
                    <circle cx={s.cx} cy={s.cy} r={s.r}></circle>
                  {:else if s.tag === 'line'}
                    <line x1={s.x1} y1={s.y1} x2={s.x2} y2={s.y2}></line>
                  {:else if s.tag === 'polyline'}
                    <polyline points={s.points}></polyline>
                  {/if}
                {/each}
              </svg>
              {#if !sidebar.open && badge}
                <span class="absolute -top-0.5 -right-0.5 size-2 rounded-full ring-2 ring-sidebar {dotClass(badge.tone)}" data-testid="sidebar-badge-dot-{item.badge_key}"></span>
              {/if}
            </span>
            {#if sidebar.open}
              <span class="truncate">{item.label}</span>
              {#if badge}
                <span
                  class="ml-auto inline-flex min-w-5 items-center justify-center rounded-full border px-1.5 py-0.2 text-[11px] font-medium tabular-nums {badgeClass(badge.tone)}"
                  data-testid="sidebar-badge-{item.badge_key}"
                >
                  {formatBadgeLabel(badge)}
                </span>
              {/if}
            {/if}
          </a>
        {/each}
      </div>
    {/if}
  </div>
{/each}
