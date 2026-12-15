<script lang="ts">
  import { untrack } from 'svelte';
  import { api } from '$lib/api/client';
  import type { ApiResponse, Collection, Field } from '$lib/api/types';
  import { auth } from '$lib/stores/auth.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import { formatExactDecimal } from '$lib/formatExactDecimal';
  import {
    fieldKey,
    formatAggregateGroupLabel,
    pickKpiGroupField,
    pickKpiNumericField,
    type AggregatePayload,
  } from './aggregateQuery';

  interface Props {
    collection: Collection;
    listFields: Field[];
    endpoint: string;
    filterParams: Record<string, string | number>;
    refreshKey?: number;
  }

  let { collection, listFields, endpoint, filterParams, refreshKey = 0 }: Props = $props();

  let payload = $state<AggregatePayload | null>(null);
  let loadedSignature = '';
  let reqSeq = 0;

  const canRead = (perm?: string) => !perm || auth.hasPermission(perm);

  const supportsAggregate = $derived(
    collection.source === 'content_type' && endpoint.startsWith('/api/v1/admin/content/')
  );
  const numericField = $derived(
    supportsAggregate ? pickKpiNumericField(collection, listFields, canRead) : null
  );
  const groupField = $derived(
    supportsAggregate ? pickKpiGroupField(collection, canRead) : null
  );

  async function loadKpis(
    ep: string,
    numF: Field | null,
    grpF: Field | null,
    filters: Record<string, string | number>
  ) {
    const seq = ++reqSeq;
    const params: Record<string, string | number> = { ...filters };
    const numKey = numF ? fieldKey(numF) : '';
    const grpKey = grpF ? fieldKey(grpF) : '';
    params.metrics = numKey ? `count,sum:${numKey},avg:${numKey}` : 'count';
    if (grpKey) {
      params.group_by = grpKey;
    }
    try {
      const res = await api.get<ApiResponse<AggregatePayload>>(`${ep}/aggregate`, { params });
      if (seq !== reqSeq) return;
      payload = res?.data ?? null;
    } catch {
      if (seq !== reqSeq) return;
      payload = null;
    }
  }

  $effect(() => {
    if (!supportsAggregate) {
      payload = null;
      loadedSignature = '';
      return;
    }
    const numF = numericField;
    const grpF = groupField;
    const filters = filterParams;
    const ep = endpoint;
    const sig = `${ep}|${numF ? fieldKey(numF) : ''}|${grpF ? fieldKey(grpF) : ''}|${refreshKey}|${JSON.stringify(filters)}`;
    if (sig === loadedSignature) return;
    loadedSignature = sig;
    untrack(() => {
      void loadKpis(ep, numF, grpF, filters);
    });
  });

  const totalCount = $derived(payload?.total?.count ?? 0);

  const topGroup = $derived.by(() => {
    const groups = payload?.groups ?? [];
    if (groups.length === 0) return null;
    return groups.reduce((best, item) => (item.count > best.count ? item : best), groups[0]);
  });

  interface KpiTile {
    id: string;
    label: string;
    value: string;
    badge?: string;
    mono?: boolean;
  }

  const tiles = $derived.by<KpiTile[]>(() => {
    if (!payload || totalCount === 0) return [];
    const list: KpiTile[] = [
      {
        id: 'total',
        label: t('schema.kpi.totalRecords'),
        value: totalCount.toLocaleString(),
        badge:
          (payload.groups?.length ?? 0) > 1
            ? t('schema.kpi.groupsCount', { count: payload.groups!.length })
            : undefined,
        mono: true,
      },
    ];
    if (numericField) {
      const numKey = fieldKey(numericField);
      const numLabel = numericField.label || numKey;
      const dec = (numericField as Field & { decimals?: number }).decimals;
      const sumRaw = payload.total?.sums?.[numKey];
      const avgRaw = payload.total?.avgs?.[numKey];
      if (sumRaw !== undefined) {
        list.push({
          id: 'sum',
          label: t('schema.kpi.sumOf', { field: numLabel }),
          value: formatExactDecimal(sumRaw, { decimals: dec }),
          mono: true,
        });
      }
      if (avgRaw !== undefined) {
        list.push({
          id: 'avg',
          label: t('schema.kpi.avgOf', { field: numLabel }),
          value: formatExactDecimal(avgRaw, { decimals: dec ?? 2 }),
          mono: true,
        });
      }
    }
    if (groupField && topGroup) {
      const grpKey = fieldKey(groupField);
      const grpLabel = groupField.label || grpKey;
      const rawKey = topGroup.key ?? topGroup.keys?.[grpKey];
      list.push({
        id: 'top_group',
        label: t('schema.kpi.topGroup', { field: grpLabel }),
        value: formatAggregateGroupLabel(groupField, rawKey),
        badge: String(topGroup.count),
      });
    }
    return list;
  });

  const gridColsClass = $derived(
    tiles.length >= 4
      ? 'grid-cols-2 lg:grid-cols-4'
      : tiles.length === 3
        ? 'grid-cols-1 sm:grid-cols-3'
        : tiles.length === 2
          ? 'grid-cols-2'
          : 'grid-cols-1 sm:grid-cols-2'
  );
</script>

{#if tiles.length > 0}
  <div
    class="grid gap-3 {gridColsClass}"
    data-testid="collection-kpi-strip"
    aria-label={collection.plural || collection.label}
  >
    {#each tiles as tile (tile.id)}
      <div class="rounded-xl border border-border bg-card px-4 py-3 shadow-xs min-w-0">
        <div class="text-[11px] font-medium text-muted-foreground truncate">{tile.label}</div>
        <div class="mt-1 flex items-baseline justify-between gap-2 min-w-0">
          <span
            class="text-lg font-semibold tracking-tight text-foreground truncate {tile.mono ? 'tabular-nums' : ''}"
          >{tile.value}</span>
          {#if tile.badge}
            <span
              class="shrink-0 inline-flex items-center rounded-md bg-muted px-1.5 py-0.5 text-[11px] font-medium text-muted-foreground tabular-nums"
            >{tile.badge}</span>
          {/if}
        </div>
      </div>
    {/each}
  </div>
{/if}
