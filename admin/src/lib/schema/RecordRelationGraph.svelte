<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import type { RelatedTab } from './RecordRelatedPanel.svelte';

  interface Props {
    centerLabel: string;
    tabs: RelatedTab[];
    activeTab?: RelatedTab;
    rows: Record<string, any>[];
    rowTitle: (row: Record<string, any>, collectionId: string) => string;
    onSelectTab: (id: string) => void;
    onOpenRecord: (collection: string, id: string) => void;
  }

  let { centerLabel, tabs, activeTab, rows, rowTitle, onSelectTab, onOpenRecord }: Props = $props();

  let hoveredId = $state<string | null>(null);

  const W = 560;
  const H = 280;
  const cx = W / 2;
  const cy = H / 2;
  const maxNodes = 12;

  const leafNodes = $derived.by(() => {
    const shown = rows.slice(0, maxNodes);
    const total = shown.length;
    if (total === 0) return [];
    const rx = 205;
    const ry = 104;
    return shown.map((row, idx) => {
      const angle = (Math.PI * 2 * idx) / total - Math.PI / 2;
      const x = Math.round(cx + Math.cos(angle) * rx);
      const y = Math.round(cy + Math.sin(angle) * ry);
      const qx = Math.round((cx + x) / 2 + (idx % 2 === 0 ? 10 : -10));
      const qy = Math.round((cy + y) / 2);
      const id = String(row.id ?? idx);
      const label = rowTitle(row, activeTab?.collection ?? '');
      return {
        id,
        label: label.length > 18 ? `${label.slice(0, 17)}…` : label,
        fullLabel: label,
        status: row.status ? String(row.status) : '',
        x,
        y,
        qx,
        qy,
      };
    });
  });

  const extraCount = $derived(Math.max(0, rows.length - maxNodes));
</script>

<div class="space-y-2.5">
  <div class="flex flex-wrap items-center gap-1.5">
    {#each tabs as tab (tab.id)}
      <button
        type="button"
        onclick={() => onSelectTab(tab.id)}
        class="inline-flex h-6 items-center gap-1 rounded-full border px-2 text-[11px] font-medium cursor-pointer transition-colors {activeTab?.id === tab.id ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-muted/40 text-muted-foreground hover:text-foreground'}"
      >
        <span>{tab.label}</span>
        <span class="tabular-nums opacity-80">{tab.count}</span>
      </button>
    {/each}
  </div>

  <div class="overflow-hidden rounded-lg border border-border bg-background/60">
    <svg viewBox="0 0 {W} {H}" class="h-64 w-full" role="img" aria-label={t('schema.related.graphAria')}>
      {#each leafNodes as node (node.id)}
        {@const active = hoveredId === null || hoveredId === node.id}
        <path
          d="M {cx} {cy} Q {node.qx} {node.qy} {node.x} {node.y}"
          fill="none"
          stroke="currentColor"
          stroke-width={hoveredId === node.id ? '2' : '1.25'}
          class="transition-opacity {hoveredId === node.id ? 'text-primary' : 'text-border'}"
          opacity={active ? 0.9 : 0.25}
        />
      {/each}

      <!-- Center hub node -->
      <g>
        <circle cx={cx} cy={cy} r="30" class="fill-primary/15 stroke-primary" stroke-width="1.75" />
        <text x={cx} y={cy + 3} text-anchor="middle" class="fill-foreground text-[10px] font-semibold">
          {centerLabel.length > 10 ? `${centerLabel.slice(0, 9)}…` : centerLabel}
        </text>
      </g>

      <!-- Outer related record nodes -->
      {#each leafNodes as node (node.id)}
        {@const active = hoveredId === null || hoveredId === node.id}
        <g
          role="button"
          tabindex="0"
          data-graph-node={node.id}
          aria-label={node.fullLabel}
          opacity={active ? 1 : 0.35}
          class="cursor-pointer outline-none transition-opacity"
          onmouseenter={() => { hoveredId = node.id; }}
          onmouseleave={() => { hoveredId = null; }}
          onfocus={() => { hoveredId = node.id; }}
          onblur={() => { hoveredId = null; }}
          onclick={() => { if (activeTab) onOpenRecord(activeTab.collection, node.id); }}
          onkeydown={(e) => {
            if ((e.key === 'Enter' || e.key === ' ') && activeTab) {
              e.preventDefault();
              onOpenRecord(activeTab.collection, node.id);
            }
          }}
        >
          <title>{node.fullLabel}{node.status ? ` (${node.status})` : ''}</title>
          <rect
            x={node.x - 46}
            y={node.y - 13}
            width="92"
            height="26"
            rx="8"
            class={hoveredId === node.id ? 'fill-accent stroke-primary' : 'fill-card stroke-border'}
            stroke-width={hoveredId === node.id ? '1.5' : '1'}
          />
          <text x={node.x} y={node.y + 3} text-anchor="middle" class="fill-foreground text-[9.5px] font-medium">
            {node.label}
          </text>
        </g>
      {/each}
    </svg>
  </div>

  {#if extraCount > 0}
    <div class="text-right text-[11px] text-muted-foreground tabular-nums">
      {t('schema.related.graphMore', { count: extraCount })}
    </div>
  {/if}
</div>
