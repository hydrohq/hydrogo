<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import type { AIAccessOverview, AIAccessToken, ApiResponse } from '$lib/api/types';
  import Badge from '$lib/components/ui/Badge.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import { t } from '$lib/i18n/index.svelte';

  const clientOrder = ['antigravity', 'cursor', 'claude_code', 'claude_desktop'] as const;
  type ClientKey = (typeof clientOrder)[number];

  let overview = $state<AIAccessOverview | null>(null);
  let loading = $state(true);
  let errorMessage = $state('');
  let errorRequestId = $state('');

  let selectedClient = $state<ClientKey>('antigravity');
  let copiedTarget = $state<string>('');
  let auditQuery = $state('');

  let revokeTarget = $state<AIAccessToken | null>(null);
  let revokingId = $state<string | null>(null);

  const activeSnippet = $derived(overview?.client_configs?.[selectedClient] || '');

  const filteredAudit = $derived.by(() => {
    const entries = overview?.audit_entries || [];
    const q = auditQuery.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((entry) =>
      `${entry.actor} ${entry.action} ${entry.resource} ${entry.target} ${entry.request_id || ''}`
        .toLowerCase()
        .includes(q),
    );
  });

  function captureError(err: any, fallbackKey: 'aiAccess.errorLoad' | 'aiAccess.errorRevoke') {
    errorMessage = err?.message || t(fallbackKey);
    errorRequestId = err?.requestId || err?.request_id || '';
  }

  function clearError() {
    errorMessage = '';
    errorRequestId = '';
  }

  async function loadOverview() {
    loading = true;
    clearError();
    try {
      const res = await api.get<ApiResponse<AIAccessOverview>>('/api/v1/admin/ai-access');
      overview = res?.data || null;
    } catch (err: any) {
      captureError(err, 'aiAccess.errorLoad');
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void loadOverview();
  });

  async function copyText(key: string, text: string) {
    if (!text) return;
    try {
      if (navigator?.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
      }
      copiedTarget = key;
      setTimeout(() => {
        if (copiedTarget === key) copiedTarget = '';
      }, 1500);
    } catch {
      copiedTarget = key;
    }
  }

  function clientTabLabel(key: ClientKey): string {
    switch (key) {
      case 'antigravity':
        return t('aiAccess.client.antigravity');
      case 'cursor':
        return t('aiAccess.client.cursor');
      case 'claude_code':
        return t('aiAccess.client.claude_code');
      case 'claude_desktop':
        return t('aiAccess.client.claude_desktop');
    }
  }

  function formatTimestamp(iso?: string | null): string {
    if (!iso) return '-';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString();
  }

  async function confirmRevokeToken() {
    if (!revokeTarget) return;
    revokingId = revokeTarget.id;
    clearError();
    try {
      await api.post(`/api/v1/admin/ai-access/tokens/${encodeURIComponent(revokeTarget.id)}/revoke`, {}); // confirmguard:allow guarded by revokeTarget confirmation Modal
      revokeTarget = null;
      await loadOverview();
    } catch (err: any) {
      captureError(err, 'aiAccess.errorRevoke');
    } finally {
      revokingId = null;
    }
  }
</script>

<div class="space-y-6">
  <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
    <div>
      <h1 class="text-2xl font-semibold tracking-tight text-foreground">{t('aiAccess.title')}</h1>
      <p class="mt-1 text-sm text-muted-foreground">{t('aiAccess.subtitle')}</p>
    </div>
    <Button variant="outline" size="sm" onclick={() => void loadOverview()} disabled={loading}>
      {t('aiAccess.refresh')}
    </Button>
  </div>

  {#if errorMessage}
    <div role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-4 py-3 text-sm text-destructive flex items-center justify-between gap-4">
      <span>{errorMessage}</span>
      {#if errorRequestId}
        <span class="font-mono text-xs opacity-80">{t('aiAccess.requestId', { id: errorRequestId })}</span>
      {/if}
    </div>
  {/if}

  {#if loading && !overview}
    <div class="py-12 flex justify-center">
      <PageSpinner />
    </div>
  {:else if overview}
    <section class="rounded-xl border border-border bg-card p-5 space-y-4 shadow-xs">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 class="text-sm font-semibold text-foreground">{t('aiAccess.endpointTitle')}</h2>
          <p class="text-xs text-muted-foreground mt-0.5">{t('aiAccess.endpointLabel')}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <Badge variant="outline" size="sm">{t('aiAccess.protocolLabel', { version: overview.protocol_version })}</Badge>
          <Badge variant={overview.auth_required ? 'success' : 'warning'} size="sm">
            {overview.auth_required ? t('aiAccess.authProtected') : t('aiAccess.authOpen')}
          </Badge>
        </div>
      </div>

      <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
        <code class="flex-1 rounded-lg border border-border bg-muted/40 px-3 py-2 font-mono text-xs text-foreground break-all">
          {overview.endpoint_url}
        </code>
        <Button variant="outline" size="sm" onclick={() => void copyText('endpoint', overview?.endpoint_url || '')}>
          {copiedTarget === 'endpoint' ? t('aiAccess.copied') : t('aiAccess.copy')}
        </Button>
      </div>

      <div class="pt-2 border-t border-border/60 space-y-3">
        <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h3 class="text-xs font-semibold uppercase tracking-wider text-muted-foreground">{t('aiAccess.clientsTitle')}</h3>
            <p class="text-xs text-muted-foreground mt-0.5">{t('aiAccess.clientsHelp')}</p>
          </div>
          <div class="inline-flex flex-wrap gap-1 rounded-lg border border-border bg-muted/30 p-1" role="tablist">
            {#each clientOrder as key (key)}
              <button
                type="button"
                role="tab"
                aria-selected={selectedClient === key}
                onclick={() => { selectedClient = key; }}
                class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors {selectedClient === key ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}"
              >
                {clientTabLabel(key)}
              </button>
            {/each}
          </div>
        </div>

        <div class="relative">
          <pre class="rounded-lg border border-border bg-muted/40 p-3 font-mono text-xs text-foreground overflow-x-auto">{activeSnippet}</pre>
          <div class="mt-2 flex justify-end">
            <Button variant="primary" size="sm" onclick={() => void copyText('snippet', activeSnippet)}>
              {copiedTarget === 'snippet' ? t('aiAccess.copied') : t('aiAccess.copy')}
            </Button>
          </div>
        </div>
      </div>

      <div class="pt-2 border-t border-border/60 space-y-2.5">
        <h3 class="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          {t('aiAccess.toolsTitle', { count: overview.tools.length })}
        </h3>
        <div class="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {#each overview.tools as tool (tool.name)}
            <div class="rounded-lg border border-border bg-background p-3 space-y-1">
              <div class="flex items-center justify-between gap-2">
                <span class="font-mono text-xs font-semibold text-foreground">{tool.name}</span>
                <Badge variant={tool.mutating ? 'warning' : 'secondary'} size="sm">
                  {tool.mutating ? t('aiAccess.toolWrite') : t('aiAccess.toolRead')}
                </Badge>
              </div>
              <p class="text-xs text-muted-foreground">{tool.description}</p>
            </div>
          {/each}
        </div>
      </div>
    </section>

    <section class="space-y-3">
      <h2 class="text-sm font-semibold text-muted-foreground uppercase tracking-wider">
        {t('aiAccess.tokensTitle')}
      </h2>
      {#if overview.tokens.length === 0}
        <div class="rounded-xl border border-dashed border-border bg-card p-6 text-center text-sm text-muted-foreground">
          {t('aiAccess.tokensEmpty')}
        </div>
      {:else}
        <div class="rounded-xl border border-border bg-card overflow-x-auto shadow-xs">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-border bg-muted/40 text-muted-foreground">
              <tr>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.name')}</th>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.kind')}</th>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.prefix')}</th>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.scopes')}</th>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.lastUsed')}</th>
                <th class="px-4 py-2.5 font-medium text-right">{t('aiAccess.col.actions')}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border/60">
              {#each overview.tokens as tok (tok.id)}
                <tr class="hover:bg-muted/30 transition-colors">
                  <td class="px-4 py-2.5 font-medium text-foreground">{tok.name}</td>
                  <td class="px-4 py-2.5"><Badge variant="outline" size="sm">{tok.kind}</Badge></td>
                  <td class="px-4 py-2.5 font-mono text-muted-foreground">{tok.prefix}...</td>
                  <td class="px-4 py-2.5">
                    <div class="flex flex-wrap gap-1">
                      {#each tok.scopes as scope (scope)}
                        <Badge variant="secondary" size="sm">{scope}</Badge>
                      {/each}
                    </div>
                  </td>
                  <td class="px-4 py-2.5 text-muted-foreground whitespace-nowrap">{formatTimestamp(tok.last_used_at)}</td>
                  <td class="px-4 py-2.5 text-right">
                    <Button
                      variant="outline"
                      size="sm"
                      onclick={() => { revokeTarget = tok; }}
                      disabled={revokingId === tok.id}
                    >
                      {revokingId === tok.id ? t('aiAccess.revoking') : t('aiAccess.revoke')}
                    </Button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>

    <section class="space-y-3">
      <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <h2 class="text-sm font-semibold text-muted-foreground uppercase tracking-wider">
          {t('aiAccess.auditTitle')}
        </h2>
        <input
          type="search"
          bind:value={auditQuery}
          placeholder={t('aiAccess.auditFilter')}
          aria-label={t('aiAccess.auditFilter')}
          class="h-8 w-full sm:w-72 rounded-md border border-border bg-background px-2.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-primary"
        />
      </div>

      {#if filteredAudit.length === 0}
        <div class="rounded-xl border border-dashed border-border bg-card p-6 text-center text-sm text-muted-foreground">
          {t('aiAccess.auditEmpty')}
        </div>
      {:else}
        <div class="rounded-xl border border-border bg-card overflow-x-auto shadow-xs">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-border bg-muted/40 text-muted-foreground">
              <tr>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.time')}</th>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.actor')}</th>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.action')}</th>
                <th class="px-4 py-2.5 font-medium">{t('aiAccess.col.target')}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border/60">
              {#each filteredAudit as row (row.id)}
                <tr class="hover:bg-muted/30 transition-colors">
                  <td class="px-4 py-2.5 text-muted-foreground whitespace-nowrap">{formatTimestamp(row.at)}</td>
                  <td class="px-4 py-2.5 font-medium text-foreground">{row.actor}</td>
                  <td class="px-4 py-2.5"><Badge variant="outline" size="sm">{row.action}</Badge></td>
                  <td class="px-4 py-2.5 font-mono text-muted-foreground">{row.target || row.resource || '-'}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>
  {/if}
</div>

<Modal
  open={revokeTarget !== null}
  title={t('aiAccess.revokeTitle')}
  description={revokeTarget ? t('aiAccess.revokeMessage', { name: revokeTarget.name, prefix: revokeTarget.prefix }) : ''}
  size="sm"
  onclose={() => { revokeTarget = null; }}
>
  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <Button variant="ghost" size="sm" onclick={() => { revokeTarget = null; }}>{t('aiAccess.cancel')}</Button>
      <Button variant="danger" size="sm" onclick={() => void confirmRevokeToken()} disabled={revokingId !== null}>
        {revokingId !== null ? t('aiAccess.revoking') : t('aiAccess.confirmRevoke')}
      </Button>
    </div>
  {/snippet}
</Modal>
