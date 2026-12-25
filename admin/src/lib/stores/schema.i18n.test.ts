import { describe, expect, it } from 'vitest';
import { localizeAppShell, localizeCollection } from './schema.svelte';
import type { AdminAppShell, Collection } from '$lib/api/types';

describe('schema localization helpers', () => {
  it('localizes collection description, option_labels, and view labels', () => {
    const col: Collection = {
      id: 'invoices',
      label: 'Invoices',
      labels: { tr: 'Faturalar' },
      description: 'Customer invoices',
      descriptions: { tr: 'Müşteri faturaları' },
      fields: [
        {
          id: 'status',
          label: 'Status',
          labels: { tr: 'Durum' },
          kind: 'select',
          options: ['draft', 'paid'],
          option_labels: {
            draft: { tr: 'Taslak' },
            paid: { tr: 'Ödendi' },
          },
        },
      ],
      views: {
        tabs: [{ id: 'paid', label: 'Paid', labels: { tr: 'Ödenenler' }, filter: 'status=paid' }],
        kanban: { id: 'board', label: 'Board', labels: { tr: 'Pano' }, field: 'status' },
        calendar: { id: 'cal', label: 'Calendar', labels: { tr: 'Takvim' }, starts_at: 's', ends_at: 'e' },
      },
    };

    const tr = localizeCollection(col, 'tr');
    expect(tr.label).toBe('Faturalar');
    expect(tr.description).toBe('Müşteri faturaları');
    expect(tr.fields[0].label).toBe('Durum');
    expect(tr.fields[0].options).toEqual([
      { value: 'draft', label: 'Taslak' },
      { value: 'paid', label: 'Ödendi' },
    ]);
    expect(tr.views?.tabs?.[0].label).toBe('Ödenenler');
    expect(tr.views?.kanban?.label).toBe('Pano');
    expect(tr.views?.calendar?.label).toBe('Takvim');

    // Original stays unmutated and missing locales keep fallbacks.
    const fr = localizeCollection(col, 'fr');
    expect(fr).toBe(col);
  });

  it('localizes app shell workspaces, sidebar groups, items, and dashboards', () => {
    const shell: AdminAppShell = {
      app_mode: true,
      show_system: true,
      workspaces: [
        {
          id: 'ops',
          label: 'Operations',
          labels: { tr: 'Operasyon' },
          app_mode: true,
          show_system: true,
          sidebar_groups: [
            {
              id: 'grp1',
              label: 'Records',
              labels: { tr: 'Kayıtlar' },
              items: [{ id: 'it1', label: 'Tasks', labels: { tr: 'Görevler' }, path: '/my-week' }],
            },
          ],
        },
      ],
      dashboards: [
        {
          id: 'ops',
          title: 'Overview',
          titles: { tr: 'Özet' },
          description: 'Live metrics',
          descriptions: { tr: 'Canlı metrikler' },
          path: '/dashboards/ops',
          widget_count: 3,
        },
      ],
    };

    const tr = localizeAppShell(shell, 'tr');
    expect(tr?.workspaces?.[0].label).toBe('Operasyon');
    expect(tr?.workspaces?.[0].sidebar_groups?.[0].label).toBe('Kayıtlar');
    expect(tr?.workspaces?.[0].sidebar_groups?.[0].items[0].label).toBe('Görevler');
    expect(tr?.dashboards?.[0].title).toBe('Özet');
    expect(tr?.dashboards?.[0].description).toBe('Canlı metrikler');
  });
});
