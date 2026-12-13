<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';

  export interface PrintTemplateMeta {
    name: string;
    label: string;
    default_profile: string;
    custom?: boolean;
  }

  interface PrintTemplatesResponse {
    templates: PrintTemplateMeta[];
    profiles: string[];
    pdf_enabled: boolean;
  }

  interface Props {
    endpoint: string;
    recordId: string;
  }

  let { endpoint, recordId }: Props = $props();

  let open = $state(false);
  let loading = $state(false);
  let error = $state<string | null>(null);
  let templates = $state<PrintTemplateMeta[]>([]);
  let profiles = $state<string[]>(['A4', 'A5', '80mm']);
  let pdfEnabled = $state(false);
  let selectedTemplate = $state('default');
  let selectedProfile = $state('A4');

  const basePrintUrl = $derived(
    `${endpoint.replace(/\/+$/, '')}/${encodeURIComponent(recordId)}/print/${encodeURIComponent(selectedTemplate)}`
  );
  const previewUrl = $derived(`${basePrintUrl}?profile=${encodeURIComponent(selectedProfile)}`);
  const pdfUrl = $derived(`${previewUrl}&format=pdf`);

  async function openModal() {
    open = true;
    loading = true;
    error = null;
    try {
      const res = await api.get<{ data: PrintTemplatesResponse }>('/api/v1/admin/print/templates');
      const data = res?.data;
      templates = Array.isArray(data?.templates) ? data.templates : [];
      if (Array.isArray(data?.profiles) && data.profiles.length > 0) {
        profiles = data.profiles;
      }
      pdfEnabled = Boolean(data?.pdf_enabled);
      if (templates.length > 0) {
        selectedTemplate = templates[0].name;
        selectedProfile = templates[0].default_profile || profiles[0] || 'A4';
      }
    } catch (err) {
      error = err instanceof ApiClientError ? err.message : t('schema.print.errLoad');
    } finally {
      loading = false;
    }
  }

  function handleTemplateChange(event: Event) {
    const next = (event.currentTarget as HTMLSelectElement).value;
    selectedTemplate = next;
    const found = templates.find((item) => item.name === next);
    if (found?.default_profile) {
      selectedProfile = found.default_profile;
    }
  }
</script>

<button
  type="button"
  onclick={openModal}
  class="h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer shadow-xs"
>{t('schema.print.button')}</button>

<Modal
  bind:open
  title={t('schema.print.title')}
  description={t('schema.print.description')}
  size="md"
  onclose={() => { open = false; }}
>
  <div class="space-y-4 text-xs">
    {#if loading}
      <div class="text-muted-foreground">{t('schema.print.loading')}</div>
    {:else if error}
      <div class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-destructive font-medium">
        {error}
      </div>
    {:else}
      <div class="space-y-1.5">
        <label for="print-template-select" class="text-xs font-medium text-foreground">
          {t('schema.print.template')}
        </label>
        <select
          id="print-template-select"
          value={selectedTemplate}
          onchange={handleTemplateChange}
          class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs text-foreground"
        >
          {#each templates as tpl (tpl.name)}
            <option value={tpl.name}>{tpl.label || tpl.name}</option>
          {/each}
        </select>
      </div>

      <div class="space-y-1.5">
        <label for="print-profile-select" class="text-xs font-medium text-foreground">
          {t('schema.print.profile')}
        </label>
        <select
          id="print-profile-select"
          bind:value={selectedProfile}
          class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs text-foreground"
        >
          {#each profiles as prof (prof)}
            <option value={prof}>{prof}</option>
          {/each}
        </select>
      </div>
    {/if}
  </div>

  {#snippet footer()}
    <div class="flex items-center justify-end gap-2">
      <button
        type="button"
        onclick={() => { open = false; }}
        class="h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
      >{t('common.cancel')}</button>
      {#if !loading && !error}
        {#if pdfEnabled}
          <a
            href={pdfUrl}
            download
            class="inline-flex items-center h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground"
          >{t('schema.print.downloadPdf')}</a>
        {/if}
        <a
          href={previewUrl}
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center h-8 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium"
        >{t('schema.print.openPreview')} ↗</a>
      {/if}
    </div>
  {/snippet}
</Modal>
