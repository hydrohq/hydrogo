import { describe, expect, it } from 'vitest';
import {
  buildDefaultWorkspaces,
  BUILTIN_WS_CONTENT,
  BUILTIN_WS_OPERATIONS,
  BUILTIN_WS_STORE,
} from './workspace.svelte';
import type { Collection } from '$lib/api/types';

const tFn = (key: string) => key;
const col = (id: string) => ({ id, label: id, source: 'content_type', read_permission: 'admin.content.read', fields: [] }) as Collection;

describe('buildDefaultWorkspaces', () => {
  it('hides the Store workspace without admin.commerce.read', () => {
    const workspaces = buildDefaultWorkspaces(
      { commerce: true, ledger: true, members: true },
      [col('products')],
      tFn,
      () => false
    );
    expect(workspaces.map((w) => w.id)).not.toContain(BUILTIN_WS_STORE);
  });

  it('shows the Store workspace with its first visible route when permitted', () => {
    const workspaces = buildDefaultWorkspaces(
      { commerce: true, ledger: true },
      [col('products')],
      tFn,
      (perm) => perm === 'admin.commerce.read'
    );
    const store = workspaces.find((w) => w.id === BUILTIN_WS_STORE);
    expect(store?.default_route).toBe('/ledger');
  });

  it('uses the first commerce route when ledger is off', () => {
    const workspaces = buildDefaultWorkspaces(
      { commerce: true },
      [col('products')],
      tFn,
      (perm) => perm === 'admin.commerce.read'
    );
    expect(workspaces.find((w) => w.id === BUILTIN_WS_STORE)?.default_route).toBe('/commerce/products');
  });

  it('hides Content when only media is on and the user cannot manage media', () => {
    const workspaces = buildDefaultWorkspaces({ media: true }, [], tFn, () => false);
    expect(workspaces.map((w) => w.id)).not.toContain(BUILTIN_WS_CONTENT);
    const permitted = buildDefaultWorkspaces(
      { media: true },
      [],
      tFn,
      (perm) => perm === 'admin.media.manage'
    );
    expect(permitted.find((w) => w.id === BUILTIN_WS_CONTENT)?.default_route).toBe('/media');
  });

  it('does not create an empty Operations workspace from dedicated-nav collections only', () => {
    const workspaces = buildDefaultWorkspaces(
      { commerce: true, workflows: false },
      [col('products'), col('variants'), col('categories'), col('reviews'), col('leads')],
      tFn,
      (perm) => perm === 'admin.commerce.read'
    );
    expect(workspaces.map((w) => w.id)).not.toContain(BUILTIN_WS_OPERATIONS);
  });

  it('routes Operations to its first visible permitted item', () => {
    const withWorkflows = buildDefaultWorkspaces(
      { workflows: true },
      [col('tickets')],
      tFn,
      (perm) => perm === 'admin.operations.manage'
    );
    expect(withWorkflows.find((w) => w.id === BUILTIN_WS_OPERATIONS)?.default_route).toBe('/approvals');

    const collectionOnly = buildDefaultWorkspaces(
      { workflows: false },
      [col('tickets')],
      tFn,
      (perm) => perm === 'admin.content.read'
    );
    expect(collectionOnly.find((w) => w.id === BUILTIN_WS_OPERATIONS)?.default_route).toBe('/content/tickets');
  });

  it('filters unreadable collections out of Operations instead of routing to a 403', () => {
    const workspaces = buildDefaultWorkspaces(
      { workflows: false },
      [col('tickets'), { ...col('secret_deals'), read_permission: 'deals.read' }],
      tFn,
      () => false
    );
    expect(workspaces.map((w) => w.id)).not.toContain(BUILTIN_WS_OPERATIONS);

    const customOnly = buildDefaultWorkspaces(
      { workflows: false },
      [{ ...col('tickets'), source: 'content_type' }, { ...col('secret_deals'), read_permission: 'deals.read' }],
      tFn,
      (perm) => perm === 'deals.read'
    );
    expect(customOnly.find((w) => w.id === BUILTIN_WS_OPERATIONS)?.default_route).toBe('/content/secret_deals');

    const genericDenied = buildDefaultWorkspaces(
      { workflows: false },
      [col('tickets')],
      tFn,
      (perm) => perm === 'deals.read'
    );
    expect(genericDenied.map((w) => w.id)).not.toContain(BUILTIN_WS_OPERATIONS);
  });

  it('filters reviews and leads from Store when the collection is unreadable', () => {
    const withoutContentRead = buildDefaultWorkspaces(
      { commerce: true, members: true },
      [col('products'), col('reviews'), col('leads')],
      tFn,
      (perm) => perm === 'admin.commerce.read'
    );
    const store = withoutContentRead.find((w) => w.id === BUILTIN_WS_STORE);
    expect(store?.default_route).toBe('/commerce/products');

    const withContentRead = buildDefaultWorkspaces(
      { commerce: false },
      [col('reviews'), { ...col('leads'), read_permission: 'leads.read' }],
      tFn,
      (perm) => perm === 'admin.commerce.read' || perm === 'leads.read'
    );
    expect(withContentRead.find((w) => w.id === BUILTIN_WS_STORE)?.default_route).toBe('/content/leads');
  });

  it('requires content read for pages/news and media permission for Content', () => {
    const noContent = buildDefaultWorkspaces({ pages: true, news: true, media: true }, [], tFn, () => false);
    expect(noContent.map((w) => w.id)).not.toContain(BUILTIN_WS_CONTENT);

    const reader = buildDefaultWorkspaces(
      { pages: true, news: true, media: true },
      [],
      tFn,
      (perm) => perm === 'admin.content.read'
    );
    expect(reader.find((w) => w.id === BUILTIN_WS_CONTENT)?.default_route).toBe('/pages');

    const newsOnly = buildDefaultWorkspaces(
      { pages: false, news: true, media: false },
      [],
      tFn,
      (perm) => perm === 'admin.content.read'
    );
    expect(newsOnly.find((w) => w.id === BUILTIN_WS_CONTENT)?.default_route).toBe('/news');
  });
});
