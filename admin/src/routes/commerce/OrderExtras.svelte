<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { auth } from '$lib/stores/auth.svelte';
  import { confirmAction } from '$lib/confirm';
  import { t } from '$lib/i18n/index.svelte';
  import { openPrintDocument } from '$lib/security/html';
  import Button from '$lib/components/ui/Button.svelte';

  interface Item { sku: string; title: string; quantity: number }
  interface Order {
    id: string; order_number?: string; created_at: string; payment_status: string; fulfillment_status: string; shipped_at?: string; delivered_at?: string; invoiced_at?: string;
    guest_name?: string; guest_email?: string; guest_phone?: string; guest_address?: string; guest_district?: string; guest_city?: string; guest_postal_code?: string; guest_country?: string;
    items: Item[];
  }
  interface Note { id: string; note: string; author?: string; created_at?: string }
  let { order, canWrite, onchanged }: { order: Order; canWrite: boolean; onchanged: () => void } = $props();

  interface Invoice { invoice_type: string; tckn?: string; vkn?: string; company_name?: string; tax_office?: string }
  let invoice = $state<Invoice | null>(null);
  let notes = $state<Note[]>([]);
  let notesAvailable = $state(true);
  let draft = $state('');
  let busy = $state(false);
  let error = $state('');

  // order_notes is an admin-only content type; when a project does not define it the notes box simply does not show.
  async function loadNotes() {
    try {
      const res = await api.get<{ data: Note[] }>('/api/v1/admin/content/order_notes', { params: { 'filter[order_id]': order.id, limit: 50, sort: '-created_at' } });
      notes = res.data ?? [];
      notesAvailable = true;
    } catch (e) {
      notesAvailable = !(e instanceof ApiClientError && e.status === 404);
    }
  }
  // Invoice details the customer typed at checkout (invoice_details content type); absent for older orders.
  async function loadInvoice() {
    invoice = null;
    try {
      const res = await api.get<{ data: Invoice[] }>('/api/v1/admin/content/invoice_details', { params: { 'filter[order_id]': order.id, limit: 1 } });
      invoice = res.data?.[0] ?? null;
    } catch {
      invoice = null;
    }
  }
  $effect(() => { void order.id; void loadNotes(); void loadInvoice(); });

  async function addNote() {
    if (!draft.trim()) return;
    busy = true;
    error = '';
    try {
      await api.post('/api/v1/admin/content/order_notes', { order_id: order.id, note: draft.trim(), author: auth.user?.email ?? '' });
      draft = '';
      await loadNotes();
    } catch (e) {
      error = e instanceof ApiClientError ? e.message : t('commerce.extras.notesSaveFailed');
    } finally {
      busy = false;
    }
  }

  async function cancelOrder() {
    const ok = await confirmAction({
      title: t('commerce.extras.cancelTitle'),
      description: t('commerce.extras.cancelDesc'),
      confirmLabel: t('commerce.extras.cancelConfirm'),
      cancelLabel: t('commerce.extras.cancelKeep'),
      variant: 'destructive'
    });
    if (!ok) return;
    busy = true;
    error = '';
    try {
      await api.post(`/api/v1/admin/commerce/orders/${encodeURIComponent(order.id)}/cancel`);
      onchanged();
    } catch (e) {
      error = e instanceof ApiClientError ? e.message : t('commerce.extras.cancelFailed');
    } finally {
      busy = false;
    }
  }

  const when = (v?: string) => (v ? new Date(v).toLocaleString('tr-TR') : '');
  const displayCode = $derived(order.order_number || `#${order.id.replace('order_', '').slice(0, 8).toUpperCase()}`);
  // Only what is actually recorded: the payment time is not stored, so no time is shown for it.
  const timeline = $derived([
    { label: t('commerce.extras.created'), at: order.created_at },
    ...(order.payment_status === 'paid' ? [{ label: t('commerce.extras.paid'), at: '' }] : []),
    ...(order.payment_status === 'failed' ? [{ label: t('commerce.extras.failed'), at: '' }] : []),
    ...(order.payment_status === 'refunded' ? [{ label: t('commerce.extras.refunded'), at: '' }] : []),
    ...(order.shipped_at && !order.shipped_at.startsWith('0001') ? [{ label: t('commerce.extras.shipped'), at: order.shipped_at }] : []),
    ...(order.delivered_at && !order.delivered_at.startsWith('0001') ? [{ label: t('commerce.extras.delivered'), at: order.delivered_at }] : []),
    ...(order.invoiced_at && !order.invoiced_at.startsWith('0001') ? [{ label: t('commerce.extras.invoiced'), at: order.invoiced_at }] : [])
  ]);

  const addressLines = () => [order.guest_name, order.guest_address, [order.guest_district, order.guest_city].filter(Boolean).join(' / '), [order.guest_postal_code, order.guest_country].filter(Boolean).join(' '), order.guest_phone].filter(Boolean) as string[];

  // The sheet is built as DOM nodes, so customer-typed values reach the page as
  // text and can never be parsed as markup. See $lib/security/html.
  const SHEET_CSS = `body{font:15px/1.5 system-ui,sans-serif;margin:32px;color:#111}h1{font-size:22px}
    h2{font-size:13px;text-transform:uppercase;letter-spacing:.1em;margin:22px 0 6px;color:#555}
    table{width:100%;border-collapse:collapse}td{padding:8px 6px;border-bottom:1px solid #ddd}.q{text-align:right;white-space:nowrap}
    .label{border:2px solid #111;padding:24px;max-width:420px;font-size:20px;line-height:1.4}
    .to{font-size:12px;letter-spacing:.2em;margin-bottom:8px}.ref{margin-top:16px;font-size:12px;color:#555}
    @media print{body{margin:12mm}}`;

  function el(doc: Document, tag: string, text?: string, cls?: string): HTMLElement {
    const node = doc.createElement(tag);
    if (text !== undefined) node.textContent = text;
    if (cls) node.className = cls;
    return node;
  }

  function printSheet(kind: 'slip' | 'label') {
    const title = kind === 'label' ? t('commerce.extras.labelTitle') : t('commerce.extras.slipTitle');
    openPrintDocument(title, SHEET_CSS, (doc) => {
      const body = doc.body;
      const addr = () => addressLines().forEach((line) => body.appendChild(el(doc, 'div', line)));
      if (kind === 'label') {
        const label = el(doc, 'div', undefined, 'label');
        label.appendChild(el(doc, 'div', t('commerce.extras.recipientUpper'), 'to'));
        addressLines().forEach((line) => label.appendChild(el(doc, 'div', line)));
        label.appendChild(el(doc, 'div', `${t('commerce.extras.orderRef')} ${displayCode}`, 'ref'));
        body.appendChild(label);
        return;
      }
      body.appendChild(el(doc, 'h1', t('commerce.extras.slipTitle')));
      body.appendChild(el(doc, 'p', `${t('commerce.extras.orderRef')} ${displayCode} · ${when(order.created_at)}`));
      body.appendChild(el(doc, 'h2', t('commerce.extras.recipient')));
      addr();
      body.appendChild(el(doc, 'h2', t('commerce.extras.items')));
      const table = el(doc, 'table');
      const tbody = el(doc, 'tbody');
      order.items.forEach((item) => {
        const row = el(doc, 'tr');
        row.appendChild(el(doc, 'td', '☐'));
        const name = el(doc, 'td');
        name.appendChild(el(doc, 'span', item.title));
        name.appendChild(el(doc, 'br'));
        name.appendChild(el(doc, 'small', item.sku));
        row.appendChild(name);
        row.appendChild(el(doc, 'td', `× ${item.quantity}`, 'q'));
        tbody.appendChild(row);
      });
      table.appendChild(tbody);
      body.appendChild(table);
    });
  }
</script>

<div class="space-y-4 border-t border-border pt-4 text-xs">
  <section>
    <h3 class="mb-2 font-medium text-muted-foreground">{t('commerce.extras.timeline')}</h3>
    <ol class="space-y-1.5 border-l border-border pl-4">
      {#each timeline as step (step.label)}
        <li class="relative"><span class="absolute -left-[1.3rem] top-1.5 size-2 rounded-full bg-primary"></span>{step.label}{#if step.at}<span class="ml-2 text-muted-foreground">{when(step.at)}</span>{/if}</li>
      {/each}
    </ol>
  </section>

  <section class="flex flex-wrap gap-2">
    <Button variant="outline" size="sm" onclick={() => printSheet('slip')}>{t('commerce.extras.printSlip')}</Button>
    <Button variant="outline" size="sm" onclick={() => printSheet('label')}>{t('commerce.extras.printLabel')}</Button>
    {#if canWrite && order.payment_status === 'pending'}
      <Button variant="danger" size="sm" loading={busy} onclick={cancelOrder}>{t('commerce.extras.cancelOrder')}</Button>
    {/if}
  </section>

  {#if invoice}
    <section>
      <h3 class="mb-2 font-medium text-muted-foreground">{t('commerce.extras.invoiceInfo')}</h3>
      <dl class="grid grid-cols-[8rem_1fr] gap-y-1 rounded-md border border-border bg-muted/40 p-3">
        <dt class="text-muted-foreground">{t('commerce.extras.invoiceType')}</dt><dd class="capitalize">{invoice.invoice_type}</dd>
        {#if invoice.invoice_type === 'kurumsal'}
          <dt class="text-muted-foreground">{t('commerce.extras.invoiceCompany')}</dt><dd>{invoice.company_name}</dd>
          <dt class="text-muted-foreground">VKN</dt><dd class="font-mono">{invoice.vkn}</dd>
          <dt class="text-muted-foreground">{t('commerce.extras.invoiceTaxOffice')}</dt><dd>{invoice.tax_office}</dd>
        {:else}
          <dt class="text-muted-foreground">TCKN</dt><dd class="font-mono">{invoice.tckn || t('commerce.extras.notProvided')}</dd>
        {/if}
      </dl>
    </section>
  {/if}

  {#if notesAvailable}
    <section>
      <h3 class="mb-2 font-medium text-muted-foreground">{t('commerce.extras.notesTitle')}</h3>
      {#if notes.length === 0}<p class="text-muted-foreground">{t('commerce.extras.notesEmpty')}</p>{/if}
      <ul class="space-y-2">
        {#each notes as n (n.id)}
          <li class="rounded-md border border-border bg-muted/40 p-2.5"><p class="whitespace-pre-wrap text-foreground">{n.note}</p><p class="mt-1 text-[11px] text-muted-foreground">{n.author ?? ''} {when(n.created_at)}</p></li>
        {/each}
      </ul>
      {#if canWrite}
        <div class="mt-2 flex gap-2">
          <textarea bind:value={draft} rows="2" placeholder={t('commerce.extras.notesPlaceholder')} class="w-full rounded-md border border-input bg-background px-3 py-1.5 text-sm"></textarea>
          <Button size="sm" disabled={busy || !draft.trim()} onclick={addNote}>{t('commerce.extras.notesAdd')}</Button>
        </div>
      {/if}
    </section>
  {/if}
  {#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
</div>
