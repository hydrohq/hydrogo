import { api, apiRequest, ApiClientError, downloadBlob } from '$lib/api/client';

export interface ImportIssue {
  row: number;
  line: number;
  field?: string;
  code: string;
  severity: string;
  message: string;
}

export interface ImportDryRunReport {
  dry_run: boolean;
  valid: boolean;
  rows: number;
  valid_rows: number;
  invalid_rows: number;
  created: number;
  errors: ImportIssue[];
  warnings: ImportIssue[];
  dry_run_token?: string;
  payload_hash?: string;
  expires_at?: string;
}

/** The text shown for a failed import: the server's message, the first field errors and the request id. */
export function importErrorMessage(err: unknown, requestIdLabel: string, fallback: string): string {
  if (!(err instanceof ApiClientError)) return fallback;
  const details = Object.entries(err.fields ?? {})
    .slice(0, 3)
    .map(([key, value]) => `${key}: ${value}`)
    .join('; ');
  return `${err.message}${details ? ` — ${details}` : ''}${err.requestId ? ` (${requestIdLabel}: ${err.requestId})` : ''}`;
}

/** Uploads a CSV file to a content type's _import endpoint; returns how many records were created. */
export async function importCsvFile(base: string, file: File): Promise<number> {
  const res = await apiRequest<{ data?: { created?: number } }>(`${base}/_import`, {
    method: 'POST',
    headers: { 'Content-Type': 'text/csv' },
    body: await file.text(),
  });
  return res?.data?.created ?? 0;
}

/** Runs schema-driven dry-run validation for a CSV or XLSX file without writing records. */
export async function dryRunImportFile(base: string, file: File): Promise<ImportDryRunReport> {
  const formData = new FormData();
  formData.append('file', file);
  const res = await api.upload<{ data: ImportDryRunReport }>(`${base}/_import?dry_run=1`, formData);
  return res.data;
}

/** Commits a validated dry-run token in one atomic, idempotent transaction. */
export async function commitDryRunImport(base: string, dryRunToken: string): Promise<number> {
  const res = await api.post<{ data?: { created?: number } }>(`${base}/_import/commit`, {
    dry_run_token: dryRunToken,
  });
  return res?.data?.created ?? 0;
}

/** Downloads a CSV or XLSX import template through the authenticated client. */
export function downloadImportTemplate(base: string, format: 'csv' | 'xlsx', examples: boolean): Promise<void> {
  const query = new URLSearchParams({ format });
  if (examples) query.set('examples', '1');
  return downloadBlob(`${base}/_template?${query.toString()}`, `import-template.${format}`);
}
