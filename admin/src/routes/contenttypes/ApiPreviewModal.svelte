<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import type { ContentTypeDefinition, ContentTypeField } from './ContentTypeSchemaModal.svelte';

  interface Props {
    open: boolean;
    collection: ContentTypeDefinition | null;
    onclose: () => void;
  }

  let { open = false, collection = null, onclose }: Props = $props();

  type TabKind = 'curl' | 'sdk' | 'mcp';
  let activeTab = $state<TabKind>('curl');
  let copiedKey = $state<string | null>(null);

  function pascalCase(id: string): string {
    return id
      .split(/[^a-zA-Z0-9]+/)
      .filter(Boolean)
      .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
      .join('') || 'RecordItem';
  }

  function sampleFieldValue(field: ContentTypeField): unknown {
    switch (field.kind) {
      case 'number':
        return 42;
      case 'boolean':
        return true;
      case 'select':
        return field.options?.[0] ?? 'default';
      case 'date':
        return '2026-12-01';
      case 'datetime':
        return '2026-12-01T12:00:00Z';
      case 'relation':
        return field.many ? ['rec_01j9a'] : 'rec_01j9a';
      case 'media':
        return 'med_01j9a';
      default:
        return field.id === 'email'
          ? 'user@example.com'
          : field.id === 'slug'
            ? 'sample-item'
            : `Sample ${field.label || field.id}`;
    }
  }

  function tsFieldType(field: ContentTypeField): string {
    switch (field.kind) {
      case 'number':
        return 'number';
      case 'boolean':
        return 'boolean';
      case 'select':
        return field.options && field.options.length > 0
          ? field.options.map((o) => JSON.stringify(o)).join(' | ')
          : 'string';
      case 'relation':
        return field.many ? 'string[]' : 'string';
      default:
        return 'string';
    }
  }

  const snippets = $derived.by(() => {
    if (!collection) {
      return { curl: [], sdk: [], mcp: [] } as Record<TabKind, Array<{ key: string; label: string; code: string }>>;
    }
    const origin =
      typeof window !== 'undefined' && window.location?.origin
        ? window.location.origin
        : 'http://127.0.0.1:8080';
    const fields = collection.fields ?? [];
    const filterField = fields.find((f) => f.filterable);
    const relationFields = fields.filter((f) => f.kind === 'relation' || f.widget === 'relation').map((f) => f.id);
    const queryParts = ['limit=20'];
    if (filterField) {
      queryParts.push(`filter[${filterField.id}]=${encodeURIComponent(String(sampleFieldValue(filterField)))}`);
    }
    if (relationFields.length > 0) {
      queryParts.push(`expand=${relationFields.join(',')}`);
    }
    const listUrl = `${origin}/api/v1/content/${collection.id}?${queryParts.join('&')}`;
    const itemUrl = `${origin}/api/v1/content/${collection.id}/{id}`;

    const samplePayload: Record<string, unknown> = {};
    for (const f of fields.slice(0, 6)) {
      samplePayload[f.id] = sampleFieldValue(f);
    }
    const payloadJson = JSON.stringify(samplePayload, null, 2);

    const curlItems: Array<{ key: string; label: string; code: string }> = [
      {
        key: 'curl-list',
        label: t('ct.apiListLabel'),
        code: `curl -sS "${listUrl}" \\\n  -H "Accept: application/json"`,
      },
      {
        key: 'curl-get',
        label: t('ct.apiGetLabel'),
        code: `curl -sS "${itemUrl}" \\\n  -H "Accept: application/json"`,
      },
      {
        key: 'curl-create',
        label: t('ct.apiCreateLabel'),
        code: `curl -sS -X POST "${origin}/api/v1/content/${collection.id}" \\\n  -H "Authorization: Bearer <token>" \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify(samplePayload)}'`,
      },
    ];
    if (collection.realtime) {
      curlItems.push({
        key: 'curl-sub',
        label: t('ct.apiSubscribeLabel'),
        code: `curl -N "${origin}/api/v1/content/${collection.id}/subscribe" \\\n  -H "Accept: text/event-stream"`,
      });
    }

    const typeName = pascalCase(collection.id);
    const tsFields = fields
      .map((f) => `  ${f.id}${f.required ? '' : '?'}: ${tsFieldType(f)};`)
      .join('\n');
    const listOptsObj: string[] = ['limit: 20'];
    if (filterField) {
      listOptsObj.push(`filter: { ${filterField.id}: ${JSON.stringify(String(sampleFieldValue(filterField)))} }`);
    }
    if (relationFields.length > 0) {
      listOptsObj.push(`expand: ${JSON.stringify(relationFields)}`);
    }

    const sdkItems: Array<{ key: string; label: string; code: string }> = [
      {
        key: 'sdk-list',
        label: t('ct.apiListLabel'),
        code: `import { createHydroGoClient } from "@hydrohq/client";

export interface ${typeName} {
  id: string;
${tsFields}
}

const client = createHydroGoClient(${JSON.stringify(origin)});

const { data, metadata } = await client
  .collection<${typeName}>(${JSON.stringify(collection.id)})
  .list({ ${listOptsObj.join(', ')} });`,
      },
      {
        key: 'sdk-create',
        label: t('ct.apiCreateLabel'),
        code: `const record = await client
  .collection<${typeName}>(${JSON.stringify(collection.id)})
  .get("rec_01j9a");

const created = await client
  .collection<${typeName}>(${JSON.stringify(collection.id)})
  .create(${payloadJson}, { token: process.env.HYDRO_TOKEN });`,
      },
    ];
    if (collection.realtime) {
      sdkItems.push({
        key: 'sdk-sub',
        label: t('ct.apiSubscribeLabel'),
        code: `const unsubscribe = client
  .collection<${typeName}>(${JSON.stringify(collection.id)})
  .subscribe((event) => {
    console.log(event.action, event.record);
  });`,
      });
    }

    const mcpItems: Array<{ key: string; label: string; code: string }> = [
      {
        key: 'mcp-schema',
        label: t('ct.apiMcpSchemaLabel'),
        code: `curl -sS -X POST "${origin}/api/v1/mcp" \\
  -H "Authorization: Bearer <token>" \\
  -H "Content-Type: application/json" \\
  -d '${JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'list_content_types', arguments: {} } })}'`,
      },
      {
        key: 'mcp-list',
        label: t('ct.apiMcpListLabel'),
        code: `curl -sS -X POST "${origin}/api/v1/mcp" \\
  -H "Authorization: Bearer <token>" \\
  -H "Content-Type: application/json" \\
  -d '${JSON.stringify({ jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'query_collection', arguments: { type: collection.id, limit: 20 } } })}'`,
      },
      {
        key: 'mcp-create',
        label: t('ct.apiMcpCreateLabel'),
        code: `curl -sS -X POST "${origin}/api/v1/mcp" \\
  -H "Authorization: Bearer <token>" \\
  -H "Content-Type: application/json" \\
  -d '${JSON.stringify({ jsonrpc: '2.0', id: 3, method: 'tools/call', params: { name: 'mutate_record', arguments: { type: collection.id, operation: 'create', data: samplePayload } } })}'`,
      },
    ];

    return { curl: curlItems, sdk: sdkItems, mcp: mcpItems };
  });

  async function copyCode(key: string, value: string) {
    try {
      await navigator.clipboard.writeText(value);
      copiedKey = key;
      setTimeout(() => {
        if (copiedKey === key) copiedKey = null;
      }, 1600);
    } catch {
      /* clipboard blocked */
    }
  }
</script>

<Modal
  {open}
  size="2xl"
  {onclose}
  title={t('ct.apiPreviewTitle', { label: collection?.label ?? '' })}
  description={t('ct.apiPreviewSubtitle', { endpoint: `/api/v1/content/${collection?.id ?? ''}` })}
>
  <div class="space-y-4 max-h-[75vh] overflow-y-auto px-1">
    <div class="flex items-center gap-1 border-b border-border pb-2" role="tablist">
      {#each (['curl', 'sdk', 'mcp'] as const) as tab}
        <button
          type="button"
          role="tab"
          aria-selected={activeTab === tab}
          onclick={() => { activeTab = tab; }}
          class={`px-3 py-1.5 rounded-md text-xs font-medium cursor-pointer transition-colors ${
            activeTab === tab
              ? 'bg-primary text-primary-foreground'
              : 'text-muted-foreground hover:text-foreground hover:bg-muted'
          }`}
        >
          {t(`ct.apiTab.${tab}`)}
        </button>
      {/each}
    </div>

    <div class="space-y-3">
      {#each snippets[activeTab] as item (item.key)}
        <div class="rounded-lg border border-border bg-muted/30 overflow-hidden">
          <div class="flex items-center justify-between px-3 py-2 border-b border-border bg-muted/50">
            <span class="text-xs font-medium text-foreground">{item.label}</span>
            <button
              type="button"
              onclick={() => copyCode(item.key, item.code)}
              class="inline-flex items-center gap-1 text-[11px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
            >
              <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
                {#if copiedKey === item.key}
                  <polyline points="20 6 9 17 4 12"></polyline>
                {:else}
                  <rect x="9" y="9" width="13" height="13" rx="2" ry="2"></rect>
                  <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path>
                {/if}
              </svg>
              <span>{copiedKey === item.key ? t('ct.apiCopied') : t('ct.apiCopy')}</span>
            </button>
          </div>
          <pre class="p-3 text-[11.5px] leading-relaxed font-mono text-foreground overflow-x-auto">{item.code}</pre>
        </div>
      {/each}
    </div>
  </div>

  {#snippet footer()}
    <Button variant="outline" size="sm" onclick={onclose}>
      {t('account.done')}
    </Button>
  {/snippet}
</Modal>
