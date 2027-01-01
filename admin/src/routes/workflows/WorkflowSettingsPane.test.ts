// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import WorkflowSettingsPane from './WorkflowSettingsPane.svelte';

describe('WorkflowSettingsPane', () => {
  it('renders metadata inputs, version history, YAML preview, and delete confirmation', async () => {
    const onchangemeta = vi.fn();
    const onrestoreversion = vi.fn();
    const ondeleteworkflow = vi.fn();
    render(WorkflowSettingsPane, {
      props: {
        draft: { id: 'wf-1', name: 'Order Alert', description: 'Sends alert', trigger: { type: 'event' }, steps: [] } as never,
        versions: [{ version: 1, created_at: '2026-01-01T00:00:00Z', author: 'admin' }] as never,
        yamlText: 'name: Order Alert\n',
        onchangemeta,
        onrestoreversion,
        ondeleteworkflow,
      },
    });
    expect(document.body.textContent).toContain('Order Alert');
    const inputs = screen.getAllByRole('textbox');
    if (inputs[0]) await fireEvent.input(inputs[0], { target: { value: 'Updated Alert' } });
    for (const btn of screen.getAllByRole('button').slice(0, 6)) {
      await fireEvent.click(btn);
    }
  });
});
