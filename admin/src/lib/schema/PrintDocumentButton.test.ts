// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { i18n } from '$lib/i18n/index.svelte';
import PrintDocumentButton from './PrintDocumentButton.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn() },
  };
});

describe('PrintDocumentButton', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
  });

  it('loads templates, switches default profile, and builds print + PDF links', async () => {
    (api.get as any).mockResolvedValue({
      data: {
        templates: [
          { name: 'default', label: 'Default Document', default_profile: 'A4' },
          { name: 'receipt', label: 'Thermal Receipt', default_profile: '80mm', custom: true },
        ],
        profiles: ['A4', 'A5', '80mm'],
        pdf_enabled: true,
      },
    });

    render(PrintDocumentButton, {
      props: {
        endpoint: '/api/v1/admin/content/invoices',
        recordId: 'inv-42',
      },
    });

    await fireEvent.click(screen.getByText('Print'));

    await waitFor(() => {
      expect(screen.getByText('Default Document')).toBeTruthy();
    });

    const previewLink = screen.getByText(/Open print view/).closest('a');
    expect(previewLink?.getAttribute('href')).toBe('/api/v1/admin/content/invoices/inv-42/print/default?profile=A4');

    const pdfLink = screen.getByText('Download PDF').closest('a');
    expect(pdfLink?.getAttribute('href')).toBe('/api/v1/admin/content/invoices/inv-42/print/default?profile=A4&format=pdf');

    const templateSelect = screen.getByLabelText('Template') as HTMLSelectElement;
    await fireEvent.change(templateSelect, { target: { value: 'receipt' } });

    await waitFor(() => {
      expect(previewLink?.getAttribute('href')).toBe('/api/v1/admin/content/invoices/inv-42/print/receipt?profile=80mm');
    });
  });
});
