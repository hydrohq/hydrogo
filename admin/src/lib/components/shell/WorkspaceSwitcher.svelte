<script lang="ts">
  import type { AdminAppWorkspace } from '$lib/api/types';

  interface Props {
    workspaces: AdminAppWorkspace[];
    activeId: string;
    collapsed?: boolean;
    onselect: (workspace: AdminAppWorkspace) => void;
  }

  let { workspaces, activeId, collapsed = false, onselect }: Props = $props();
</script>

{#if workspaces.length > 1}
  {#if collapsed}
    <div class="border-b border-sidebar-border px-2 py-2 flex flex-col gap-1">
      {#each workspaces as ws (ws.id)}
        <button
          type="button"
          title={ws.label}
          aria-pressed={ws.id === activeId}
          onclick={() => onselect(ws)}
          class="flex h-8 w-full items-center justify-center rounded-md text-xs font-semibold cursor-pointer transition-colors {ws.id === activeId ? 'bg-sidebar-accent text-sidebar-accent-foreground' : 'text-sidebar-foreground/70 hover:bg-sidebar-accent/60'}"
        >
          {(ws.label || ws.id).slice(0, 2).toUpperCase()}
        </button>
      {/each}
    </div>
  {:else}
    <div class="border-b border-sidebar-border px-2 py-2">
      <div class="grid gap-1 rounded-lg bg-sidebar-accent/40 p-1" style={`grid-template-columns: repeat(${Math.min(workspaces.length, 3)}, minmax(0, 1fr));`}>
        {#each workspaces as ws (ws.id)}
          <button
            type="button"
            aria-pressed={ws.id === activeId}
            onclick={() => onselect(ws)}
            class="truncate rounded-md px-2 py-1 text-[11px] font-medium cursor-pointer transition-colors {ws.id === activeId ? 'bg-background text-foreground shadow-xs' : 'text-sidebar-foreground/75 hover:text-sidebar-foreground'}"
          >
            {ws.label}
          </button>
        {/each}
      </div>
    </div>
  {/if}
{/if}
