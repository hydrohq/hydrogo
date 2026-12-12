import { api } from '$lib/api/client';
import type { AdminAppShell, AdminSchema, Collection, ApiResponse } from '$lib/api/types';
import { i18n } from '$lib/i18n/index.svelte';

/** Swaps in the content type's own translation for the active admin language, if it has one. */
export function localizeCollection(collection: Collection, locale: string): Collection {
  const fields = collection.fields?.some((field) => field.labels?.[locale])
    ? collection.fields.map((field) => (field.labels?.[locale] ? { ...field, label: field.labels[locale] } : field))
    : collection.fields;
  const label = collection.labels?.[locale];
  if (!label && fields === collection.fields) return collection;
  return { ...collection, label: label || collection.label, fields };
}

class SchemaState {
  schema = $state<AdminSchema | null>(null);
  isLoading = $state(false);
  error = $state<string | null>(null);

  // Derived once per schema/language change, so callers keep stable object identities.
  readonly resources: Collection[] = $derived(
    (this.schema?.resources || []).map((collection) => localizeCollection(collection, i18n.locale))
  );

  get collections(): Collection[] {
    return this.resources.filter(r => r.source === 'content_type' || !r.source);
  }

  get modules(): Record<string, boolean> {
    return this.schema?.modules || {};
  }

  get locales(): string[] {
    return this.schema?.locales?.all || ['en'];
  }

  get defaultLocale(): string {
    return this.schema?.locales?.default || 'en';
  }

  get platform(): boolean {
    return Boolean(this.schema?.platform);
  }

  get siteUrl(): string {
    return this.schema?.site_url || '';
  }

  get externalStorefront(): boolean {
    return Boolean(this.schema?.external_storefront);
  }

  get appShell(): AdminAppShell | null {
    return this.schema?.app_shell ?? null;
  }

  getCollection(id: string): Collection | undefined {
    return this.resources.find(r => r.id === id);
  }

  private inflight: Promise<void> | null = null;

  /** Concurrent callers (sign-in and the app shell both ask right after login) share one request. */
  loadSchema(force = false): Promise<void> {
    if (this.inflight) return this.inflight;
    if (this.schema && !this.error && !force) return Promise.resolve();
    this.inflight = this.fetchSchema().finally(() => {
      this.inflight = null;
    });
    return this.inflight;
  }

  private async fetchSchema(): Promise<void> {
    this.isLoading = true;
    this.error = null;
    try {
      const res = await api.get<ApiResponse<AdminSchema>>('/api/v1/admin/schema');
      if (res && res.data) {
        this.schema = res.data;
      }
    } catch (err: any) {
      this.error = err.message || 'Failed to load admin schema';
      console.error('Schema load error:', err);
    } finally {
      this.isLoading = false;
    }
  }
}

export const schema = new SchemaState();
