<script lang="ts">
  import Modal from '$lib/components/ui/Modal.svelte';
  import Badge from '$lib/components/ui/Badge.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import {
    commitDryRunImport,
    downloadImportTemplate,
    dryRunImportFile,
    importErrorMessage,
    type ImportDryRunReport,
  } from './csvImport';

  interface Props {
    open: boolean;
    base: string;
    label: string;
    onclose: () => void;
    onimported: (created: number) => void;
  }

  let { open = $bindable(false), base, label, onclose, onimported }: Props = $props();

  let selectedFile = $state<File | null>(null);
  let report = $state<ImportDryRunReport | null>(null);
  let validating = $state(false);
  let committing = $state(false);
  let error = $state<string | null>(null);

  function resetState() {
    selectedFile = null;
    report = null;
    error = null;
    validating = false;
    committing = false;
  }

  function close() {
    resetState();
    onclose();
  }

  async function downloadTemplate(format: 'csv' | 'xlsx', examples: boolean) {
    error = null;
    try {
      await downloadImportTemplate(base, format, examples);
    } catch (err) {
      error = importErrorMessage(err, t('schema.requestId'), t('schema.importFailed'));
    }
  }

  function handleFileChange(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    selectedFile = input.files?.[0] ?? null;
    report = null;
    error = null;
  }

  async function runDryRun() {
    if (!selectedFile) return;
    validating = true;
    error = null;
    report = null;
    try {
      report = await dryRunImportFile(base, selectedFile);
    } catch (err) {
      error = importErrorMessage(err, t('schema.requestId'), t('schema.importFailed'));
    } finally {
      validating = false;
    }
  }

  async function runCommit() {
    if (!report?.valid || !report.dry_run_token) return;
    committing = true;
    error = null;
    try {
      const created = await commitDryRunImport(base, report.dry_run_token);
      resetState();
      onimported(created);
    } catch (err) {
      error = importErrorMessage(err, t('schema.requestId'), t('schema.importFailed'));
    } finally {
      committing = false;
    }
  }
</script>

<Modal
  bind:open
  title={t('schema.import.title', { name: label })}
  description={t('schema.import.description')}
  size="xl"
  onclose={close}
>
  <div class="space-y-4 text-xs">
    <div class="rounded-lg border border-border bg-muted/30 p-3 space-y-2">
      <div class="font-medium text-foreground">{t('schema.import.templates')}</div>
      <div class="flex flex-wrap gap-2">
        <button type="button" onclick={() => downloadTemplate('csv', false)} class="rounded border border-input bg-background px-2.5 py-1 hover:bg-accent transition-colors cursor-pointer">{t('schema.import.csvEmpty')}</button>
        <button type="button" onclick={() => downloadTemplate('csv', true)} class="rounded border border-input bg-background px-2.5 py-1 hover:bg-accent transition-colors cursor-pointer">{t('schema.import.csvExamples')}</button>
        <button type="button" onclick={() => downloadTemplate('xlsx', false)} class="rounded border border-input bg-background px-2.5 py-1 hover:bg-accent transition-colors cursor-pointer">{t('schema.import.xlsxEmpty')}</button>
        <button type="button" onclick={() => downloadTemplate('xlsx', true)} class="rounded border border-input bg-background px-2.5 py-1 hover:bg-accent transition-colors cursor-pointer">{t('schema.import.xlsxExamples')}</button>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-3">
      <label class="flex-1 min-w-[200px]">
        <span class="sr-only">{t('schema.import.chooseFile')}</span>
        <input
          type="file"
          accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
          aria-label={t('schema.import.chooseFile')}
          onchange={handleFileChange}
          class="block w-full rounded-md border border-input bg-background px-3 py-1.5 text-xs text-foreground file:mr-3 file:rounded file:border-0 file:bg-muted file:px-2.5 file:py-1 file:text-xs file:font-medium"
        />
      </label>
      <button
        type="button"
        disabled={!selectedFile || validating || committing}
        onclick={runDryRun}
        class="h-8 px-3 rounded-md border border-input bg-background hover:bg-accent font-medium text-foreground disabled:opacity-50 cursor-pointer transition-colors"
      >{validating ? t('schema.import.validating') : t('schema.import.validate')}</button>
    </div>

    {#if error}
      <div class="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-destructive font-medium">
        {error}
      </div>
    {/if}

    {#if report}
      <div class="rounded-lg border border-border bg-card p-3 space-y-3">
        <div class="flex items-center justify-between gap-2 flex-wrap">
          <span class="font-medium text-foreground tabular-nums">
            {t('schema.import.summary', { total: report.rows, valid: report.valid_rows, invalid: report.invalid_rows })}
          </span>
          <Badge variant={report.valid ? 'success' : 'destructive'} size="sm">
            {report.valid ? t('schema.import.ready') : t('schema.import.blocked')}
          </Badge>
        </div>

        {#if report.errors.length > 0}
          <div class="space-y-1.5">
            <div class="font-medium text-destructive">{t('schema.import.errors', { count: report.errors.length })}</div>
            <div class="max-h-52 overflow-auto rounded border border-border">
              <table class="w-full text-left border-collapse">
                <thead class="bg-muted/50 text-[11px] text-muted-foreground">
                  <tr>
                    <th class="px-2.5 py-1.5 font-medium">{t('schema.import.rowCol')}</th>
                    <th class="px-2.5 py-1.5 font-medium">{t('schema.import.fieldCol')}</th>
                    <th class="px-2.5 py-1.5 font-medium">{t('schema.import.messageCol')}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-border">
                  {#each report.errors as issue, idx (`err-${issue.row}-${issue.field ?? idx}-${idx}`)}
                    <tr>
                      <td class="px-2.5 py-1.5 font-mono tabular-nums">{issue.row}</td>
                      <td class="px-2.5 py-1.5 font-mono">{issue.field || '—'}</td>
                      <td class="px-2.5 py-1.5 text-destructive">{issue.message}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          </div>
        {/if}

        {#if report.warnings.length > 0}
          <div class="space-y-1">
            <div class="font-medium text-amber-600">{t('schema.import.warnings', { count: report.warnings.length })}</div>
            <ul class="list-disc pl-5 space-y-0.5 text-muted-foreground max-h-32 overflow-auto">
              {#each report.warnings as warn, idx (`warn-${warn.row}-${idx}`)}
                <li>#{warn.row} {warn.field ? `(${warn.field}) ` : ''}{warn.message}</li>
              {/each}
            </ul>
          </div>
        {/if}
      </div>
    {/if}
  </div>

  {#snippet footer()}
    <div class="flex items-center justify-end gap-2">
      <button
        type="button"
        onclick={close}
        class="h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium cursor-pointer"
      >{t('common.cancel')}</button>
      {#if report?.valid && report.dry_run_token}
        <button
          type="button"
          disabled={committing}
          onclick={runCommit}
          class="h-8 px-3 rounded-md bg-primary text-primary-foreground hover:bg-primary/90 text-xs font-medium disabled:opacity-50 cursor-pointer"
        >{committing ? t('schema.import.committing') : t('schema.import.commit', { count: report.valid_rows })}</button>
      {/if}
    </div>
  {/snippet}
</Modal>
