// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { confirmAction } from '$lib/confirm';
import { i18n } from '$lib/i18n/index.svelte';
import FormActionsCard from './FormActionsCard.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { post: vi.fn() },
  };
});

vi.mock('$lib/confirm', () => ({
  confirmAction: vi.fn(),
}));

describe('FormActionsCard', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
  });

  it('runs a parameterized declarative action via ActionInputModal with Idempotency-Key', async () => {
    (api.post as any).mockResolvedValue({ data: { id: 'rec-1', status: 'ok' } });
    const onactiondone = vi.fn();

    render(FormActionsCard, {
      props: {
        actions: [],
        declarativeActions: [
          {
            id: 'approve',
            label: 'Approve',
            scope: 'record',
            inputs: [{ id: 'reason', label: 'Reason', kind: 'text', required: true }],
          },
        ],
        endpoint: '/api/v1/admin/content/invoices',
        recordId: 'inv-1',
        version: 3,
        onactiondone,
      },
    });

    await fireEvent.click(screen.getByText('Approve'));
    await fireEvent.input(screen.getByLabelText(/Reason/), { target: { value: 'Verified' } });
    await fireEvent.click(screen.getByText('Run'));

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/invoices/inv-1/actions/approve',
        { version: 3, inputs: { reason: 'Verified' } },
        expect.objectContaining({
          headers: expect.objectContaining({ 'Idempotency-Key': expect.any(String) }),
        })
      );
      expect(onactiondone).toHaveBeenCalledWith('Approve completed.');
    });
  });

  it('confirms and posts amend, then notifies onamended with new id', async () => {
    (confirmAction as any).mockResolvedValue(true);
    (api.post as any).mockResolvedValue({ data: { id: 'inv-2' } });
    const onamended = vi.fn();

    render(FormActionsCard, {
      props: {
        actions: [],
        canAmend: true,
        endpoint: '/api/v1/admin/content/invoices',
        recordId: 'inv-1',
        version: 2,
        onamended,
      },
    });

    await fireEvent.click(screen.getByText('Cancel & amend'));
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/api/v1/admin/content/invoices/inv-1/amend', { version: 2 });
      expect(onamended).toHaveBeenCalledWith('inv-2');
    });
  });

  it('confirms and posts conversion with Idempotency-Key, then navigates via onconverted', async () => {
    (confirmAction as any).mockResolvedValue(true);
    (api.post as any).mockResolvedValue({ data: { id: 'inv-9' }, meta: { target_type: 'invoices' } });
    const onconverted = vi.fn();

    render(FormActionsCard, {
      props: {
        actions: [],
        conversions: [{ id: 'to_invoice', label: 'Convert to Invoice', target: 'invoices', single: true }],
        endpoint: '/api/v1/admin/content/quotes',
        recordId: 'qt-1',
        version: 4,
        onconverted,
      },
    });

    await fireEvent.click(screen.getByText('Convert to Invoice'));
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/quotes/qt-1/convert/to_invoice',
        { version: 4 },
        expect.objectContaining({
          headers: expect.objectContaining({ 'Idempotency-Key': expect.any(String) }),
        })
      );
      expect(onconverted).toHaveBeenCalledWith('invoices', 'inv-9');
    });
  });

  it('requires confirmation on a record action declaring confirm and skips when cancelled', async () => {
    (confirmAction as any).mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    (api.post as any).mockResolvedValue({ data: { id: 'inv-1', status: 'ok' } });

    render(FormActionsCard, {
      props: {
        actions: [],
        declarativeActions: [
          {
            id: 'void_remote',
            label: 'Void Remote',
            scope: 'record',
            style: 'danger',
            confirm: {
              enabled: true,
              title: 'Void this invoice?',
              message: 'Irreversible.',
              button: 'Confirm Void',
              style: 'danger',
              require_text: 'VOID',
            },
          },
        ],
        endpoint: '/api/v1/admin/content/invoices',
        recordId: 'inv-1',
        version: 1,
      },
    });

    await fireEvent.click(screen.getByText('Void Remote'));
    expect(confirmAction).toHaveBeenCalledWith(
      expect.objectContaining({
        title: 'Void this invoice?',
        description: 'Irreversible.',
        confirmLabel: 'Confirm Void',
        variant: 'destructive',
        requireText: 'VOID',
      })
    );
    expect(api.post).not.toHaveBeenCalled();

    await fireEvent.click(screen.getByText('Void Remote'));
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/invoices/inv-1/actions/void_remote',
        { version: 1, inputs: {} },
        expect.objectContaining({
          headers: expect.objectContaining({ 'Idempotency-Key': expect.any(String) }),
        })
      );
    });
  });
});
