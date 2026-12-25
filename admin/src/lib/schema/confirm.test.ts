import { describe, expect, it } from 'vitest';
import { actionButtonClasses, resolveConfirmPrompt } from './confirm';
import { localizeCollection } from '$lib/stores/schema.svelte';
import type { Collection } from '$lib/api/types';

describe('resolveConfirmPrompt & actionButtonClasses', () => {
  it('respects explicit confirm: false override', () => {
    const res = resolveConfirmPrompt(
      { enabled: false },
      { defaultEnabled: true, title: 'Default?', confirmLabel: 'Go' }
    );
    expect(res).toBeNull();
  });

  it('merges declarative confirm fields with defaults and require_text', () => {
    const res = resolveConfirmPrompt(
      {
        enabled: true,
        title: 'Void invoice?',
        message: 'Irreversible.',
        button: 'Void',
        style: 'danger',
        require_text: 'VOID',
      },
      { defaultEnabled: false, title: 'Fallback', confirmLabel: 'Run' }
    );
    expect(res).toEqual({
      title: 'Void invoice?',
      description: 'Irreversible.',
      confirmLabel: 'Void',
      variant: 'destructive',
      requireText: 'VOID',
    });
  });

  it('returns danger style classes for danger actions', () => {
    expect(actionButtonClasses('danger')).toContain('text-destructive');
    expect(actionButtonClasses('primary')).toContain('bg-primary/10');
  });

  it('localizes field help/placeholder, actions, conversions, and state transition confirms', () => {
    const col: Collection = {
      id: 'invoices',
      label: 'Invoices',
      fields: [
        {
          id: 'code',
          label: 'Code',
          help: 'Invoice code',
          helps: { tr: 'Fatura kodu' },
          placeholder: 'INV-1',
          placeholders: { tr: 'FAT-1' },
          kind: 'text',
        },
      ],
      actions: [
        {
          id: 'remind',
          label: 'Remind',
          labels: { tr: 'Hatırlat' },
          confirm: { enabled: true, title: 'Send?', titles: { tr: 'Gönderilsin mi?' } },
        },
      ],
      bulk_actions: [
        {
          id: 'archive',
          label: 'Archive',
          labels: { tr: 'Arşivle' },
        },
      ],
      conversions: [
        {
          id: 'to_receipt',
          label: 'To Receipt',
          labels: { tr: 'Makbuza Dönüştür' },
          target: 'receipts',
          confirm: { enabled: true, button: 'Convert', buttons: { tr: 'Dönüştür' } },
        },
      ],
      state_machine: {
        field: 'status',
        initial: 'draft',
        transitions: [
          {
            from: 'draft',
            to: 'void',
            label: 'Void',
            labels: { tr: 'İptal Et' },
            style: 'danger',
            confirm: { enabled: true, message: 'Lock record', messages: { tr: 'Kaydı kilitle' } },
          },
        ],
      },
    };

    const trCol = localizeCollection(col, 'tr');
    expect(trCol.fields[0].help).toBe('Fatura kodu');
    expect(trCol.fields[0].placeholder).toBe('FAT-1');
    expect(trCol.actions?.[0].label).toBe('Hatırlat');
    expect(trCol.actions?.[0].confirm?.title).toBe('Gönderilsin mi?');
    expect(trCol.bulk_actions?.[0].label).toBe('Arşivle');
    expect(trCol.conversions?.[0].label).toBe('Makbuza Dönüştür');
    expect(trCol.conversions?.[0].confirm?.button).toBe('Dönüştür');
    expect(trCol.state_machine?.transitions[0].label).toBe('İptal Et');
    expect(trCol.state_machine?.transitions[0].confirm?.message).toBe('Kaydı kilitle');
  });
});
