// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import { i18n } from '$lib/i18n/index.svelte';
import ActionInputModal from './ActionInputModal.svelte';

describe('ActionInputModal', () => {
  beforeEach(() => {
    i18n.locale = 'en';
  });

  it('collects typed parameter inputs and submits them', async () => {
    const onsubmit = vi.fn();
    render(ActionInputModal, {
      props: {
        open: true,
        title: 'Approve Order',
        inputs: [
          { id: 'comment', label: 'Comment', kind: 'text', required: true },
          { id: 'discount', label: 'Discount', kind: 'number' },
          { id: 'notify', label: 'Notify customer', kind: 'boolean' },
        ],
        onclose: vi.fn(),
        onsubmit,
      },
    });

    await fireEvent.input(screen.getByLabelText(/Comment/), { target: { value: 'Looks good' } });
    await fireEvent.input(screen.getByLabelText(/Discount/), { target: { value: '15' } });
    await fireEvent.click(screen.getByLabelText('Notify customer'));
    await fireEvent.click(screen.getByText('Run'));

    expect(onsubmit).toHaveBeenCalledWith({
      comment: 'Looks good',
      discount: 15,
      notify: true,
    });
  });
});
