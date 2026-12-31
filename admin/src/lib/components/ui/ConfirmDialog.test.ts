// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { i18n } from '$lib/i18n/index.svelte';
import ConfirmDialog from './ConfirmDialog.svelte';

describe('ConfirmDialog', () => {
  beforeEach(() => {
    i18n.locale = 'en';
  });

  it('disables confirm until requireText matches exactly and clears input on reopen', async () => {
    const onconfirm = vi.fn();
    const oncancel = vi.fn();

    const { rerender } = render(ConfirmDialog, {
      props: {
        open: true,
        title: 'Void invoice?',
        description: 'Cannot be undone.',
        confirmLabel: 'Void Invoice',
        cancelLabel: 'Cancel',
        variant: 'destructive',
        requireText: 'VOID',
        onconfirm,
        oncancel,
      },
    });

    const confirmBtn = screen.getByRole('button', { name: 'Void Invoice' }) as HTMLButtonElement;
    const input = screen.getByTestId('confirm-require-input') as HTMLInputElement;

    expect(confirmBtn.disabled).toBe(true);
    await fireEvent.input(input, { target: { value: 'void' } });
    expect(confirmBtn.disabled).toBe(true);

    await fireEvent.input(input, { target: { value: 'VOID' } });
    expect(confirmBtn.disabled).toBe(false);
    await fireEvent.click(confirmBtn);
    expect(onconfirm).toHaveBeenCalledTimes(1);

    await rerender({ open: false });
    await rerender({ open: true });
    const reopenedInput = screen.getByTestId('confirm-require-input') as HTMLInputElement;
    expect(reopenedInput.value).toBe('');
    expect((screen.getByRole('button', { name: 'Void Invoice' }) as HTMLButtonElement).disabled).toBe(true);

    const dialogRoot = screen.getByRole('alertdialog').parentElement!;
    expect(dialogRoot.parentElement).toBe(document.body);
    expect(dialogRoot.className).toContain('z-[75]');
  });
});
