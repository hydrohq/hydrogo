// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import { auth } from '$lib/stores/auth.svelte';
import type { CollectionStateMachine, Field } from '$lib/api/types';
import FormStateStepper from './FormStateStepper.svelte';

const sampleMachine: CollectionStateMachine = {
  field: 'status',
  initial: 'draft',
  transitions: [
    { from: 'draft', to: 'sent' },
    { from: 'sent', to: 'paid', permission: 'invoices.mark_paid' },
    { from: 'draft', to: 'cancelled' },
    { from: 'sent', to: 'cancelled' },
  ],
};

const sampleFields: Field[] = [
  {
    id: 'status',
    label: 'Status',
    kind: 'select',
    options: [
      { label: 'Draft', value: 'draft' },
      { label: 'Sent', value: 'sent' },
      { label: 'Paid', value: 'paid' },
      { label: 'Cancelled', value: 'cancelled' },
    ],
  },
];

describe('FormStateStepper', () => {
  beforeEach(() => {
    auth.user = { id: 'u1', email: 'editor@example.com', role: 'editor', active: true };
    auth.permissions = [];
  });

  it('orders forward stages first, marks prior completed, and triggers allowed next transition', async () => {
    auth.permissions = ['invoices.mark_paid'];
    const onChangeState = vi.fn();

    const { getByTestId } = render(FormStateStepper, {
      props: {
        machine: sampleMachine,
        fields: sampleFields,
        currentState: 'sent',
        onChangeState,
      },
    });

    const stepper = getByTestId('form-state-stepper');
    const buttons = Array.from(stepper.querySelectorAll('button[data-stage]')) as HTMLButtonElement[];
    expect(buttons.map((b) => b.dataset.stage)).toEqual(['draft', 'sent', 'paid', 'cancelled']);

    const draftBtn = buttons[0];
    const sentBtn = buttons[1];
    const paidBtn = buttons[2];
    const cancelBtn = buttons[3];

    expect(sentBtn.dataset.current).toBe('true');
    expect(draftBtn.disabled).toBe(true);
    expect(paidBtn.disabled).toBe(false);
    expect(cancelBtn.disabled).toBe(false);

    await fireEvent.click(paidBtn);
    expect(onChangeState).toHaveBeenCalledWith('paid');
  });

  it('disables permission-gated transition when user lacks permission', () => {
    const onChangeState = vi.fn();
    const { getByTestId } = render(FormStateStepper, {
      props: {
        machine: sampleMachine,
        fields: sampleFields,
        currentState: 'sent',
        onChangeState,
      },
    });

    const paidBtn = getByTestId('form-state-stepper').querySelector('button[data-stage="paid"]') as HTMLButtonElement;
    expect(paidBtn.disabled).toBe(true);
  });
});
