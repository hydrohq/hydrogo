// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { i18n } from '$lib/i18n/index.svelte';
import ApiPreviewModal from './ApiPreviewModal.svelte';
import type { ContentTypeDefinition } from './ContentTypeSchemaModal.svelte';

const sampleCollection: ContentTypeDefinition = {
  id: 'articles',
  label: 'Articles',
  public: true,
  realtime: true,
  fields: [
    { id: 'title', label: 'Title', kind: 'text', required: true },
    { id: 'category', label: 'Category', kind: 'select', options: ['engineering', 'product'], filterable: true },
    { id: 'author', label: 'Author', kind: 'relation', to: 'team' },
  ],
};

describe('ApiPreviewModal', () => {
  it('renders tailored cURL, @hydrohq/client, and MCP snippets for the collection', async () => {
    i18n.locale = 'en';
    const onclose = vi.fn();

    render(ApiPreviewModal, {
      props: {
        open: true,
        collection: sampleCollection,
        onclose,
      },
    });

    expect(screen.getByText('API Preview: Articles')).toBeTruthy();
    expect(screen.getByText(/filter\[category\]=engineering&expand=author/)).toBeTruthy();
    expect(screen.getByText(/\/api\/v1\/content\/articles\/subscribe/)).toBeTruthy();

    await fireEvent.click(screen.getByRole('tab', { name: '@hydrohq/client' }));
    expect(screen.getByText(/export interface Articles/)).toBeTruthy();
    expect(screen.getAllByText(/\.collection<Articles>\("articles"\)/).length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText(/\.subscribe\(\(event\) =>/)).toBeTruthy();

    await fireEvent.click(screen.getByRole('tab', { name: 'MCP' }));
    expect(screen.getByText(/"name":"list_content_types"/)).toBeTruthy();
    expect(screen.getByText(/"name":"query_collection"/)).toBeTruthy();
    expect(screen.getByText(/"name":"mutate_record"/)).toBeTruthy();
    expect(screen.getByText(/"operation":"create"/)).toBeTruthy();
    expect(screen.queryByText(/schema_get|content_list|content_create/)).toBeNull();
  });
});
