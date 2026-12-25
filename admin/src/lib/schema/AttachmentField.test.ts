// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { confirmAction } from '$lib/confirm';
import { i18n } from '$lib/i18n/index.svelte';
import AttachmentField from './AttachmentField.svelte';

vi.mock('$lib/confirm', () => ({
  confirmAction: vi.fn(async () => true),
}));

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      get: vi.fn(),
      upload: vi.fn(),
      delete: vi.fn(),
    },
  };
});

describe('AttachmentField', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(confirmAction).mockResolvedValue(true);
    i18n.locale = 'en';
  });

  it('shows save-first hint when record is not yet created', () => {
    render(AttachmentField, {
      props: {
        endpoint: '/api/v1/admin/content/intake_forms',
        fieldId: 'consent_pdf',
        label: 'Consent PDF',
      },
    });
    expect(screen.getByText('Save this record first to upload private attachments.')).toBeTruthy();
    expect(api.get).not.toHaveBeenCalled();
  });

  it('lists, uploads, and deletes private attachments for a saved record', async () => {
    (api.get as any).mockResolvedValue({
      data: [
        {
          id: 'att-1',
          field_id: 'consent_pdf',
          filename: 'signed-consent.pdf',
          mime_type: 'application/pdf',
          size_bytes: 2048,
          visibility: 'private',
          created_at: '2026-12-13T00:00:00Z',
        },
      ],
    });
    (api.upload as any).mockResolvedValue({
      data: {
        id: 'att-2',
        field_id: 'consent_pdf',
        filename: 'id-card.png',
        mime_type: 'image/png',
        size_bytes: 4096,
        visibility: 'private',
        created_at: '2026-12-13T00:01:00Z',
      },
    });
    (api.delete as any).mockResolvedValue({});

    render(AttachmentField, {
      props: {
        endpoint: '/api/v1/admin/content/intake_forms',
        recordId: 'rec-1',
        fieldId: 'consent_pdf',
        label: 'Consent PDF',
      },
    });

    await waitFor(() => {
      expect(screen.getByText('signed-consent.pdf')).toBeTruthy();
    });
    const downloadLink = screen.getByText('Download').closest('a');
    expect(downloadLink?.getAttribute('href')).toBe('/api/v1/admin/content/intake_forms/rec-1/attachments/att-1');

    const input = screen.getByLabelText('Consent PDF') as HTMLInputElement;
    const file = new File(['hello'], 'id-card.png', { type: 'image/png' });
    await fireEvent.change(input, { target: { files: [file] } });

    await waitFor(() => {
      expect(api.upload).toHaveBeenCalledTimes(1);
      expect(screen.getByText('id-card.png')).toBeTruthy();
    });

    const deleteButtons = screen.getAllByText('Delete');
    vi.mocked(confirmAction).mockResolvedValueOnce(false);
    await fireEvent.click(deleteButtons[0]);
    expect(api.delete).not.toHaveBeenCalled();

    await fireEvent.click(deleteButtons[0]);
    await waitFor(() => {
      expect(confirmAction).toHaveBeenCalledTimes(2);
      expect(api.delete).toHaveBeenCalledWith('/api/v1/admin/content/intake_forms/rec-1/attachments/att-1');
      expect(screen.queryByText('signed-consent.pdf')).toBeNull();
    });
  });

  it('hides upload and delete controls when readOnly is true', async () => {
    (api.get as any).mockResolvedValue({
      data: [
        {
          id: 'att-1',
          field_id: 'consent_pdf',
          filename: 'signed-consent.pdf',
          mime_type: 'application/pdf',
          size_bytes: 1024,
          visibility: 'private',
          created_at: '2026-12-13T00:00:00Z',
        },
      ],
    });

    render(AttachmentField, {
      props: {
        endpoint: '/api/v1/admin/content/intake_forms',
        recordId: 'rec-1',
        fieldId: 'consent_pdf',
        label: 'Consent PDF',
        readOnly: true,
      },
    });

    await waitFor(() => {
      expect(screen.getByText('signed-consent.pdf')).toBeTruthy();
    });
    expect(screen.queryByText('Upload file')).toBeNull();
    expect(screen.queryByText('Delete')).toBeNull();
  });
});
