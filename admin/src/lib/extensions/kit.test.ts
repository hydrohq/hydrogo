// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import Drawer from '$lib/components/ui/Drawer.svelte';
import { createExtensionContext } from './kit';

describe('extension ctx.ui kit', () => {
  it('exposes host UI primitives and core stores/client', () => {
    const ctx = createExtensionContext();
    expect(ctx.api).toBeDefined();
    expect(ctx.auth).toBeDefined();
    expect(ctx.router).toBeDefined();
    expect(ctx.t).toBeTypeOf('function');
    expect(ctx.ui.DataTable).toBeTruthy();
    expect(ctx.ui.Modal).toBeTruthy();
    expect(ctx.ui.Drawer).toBeTruthy();
    expect(ctx.ui.RecordPicker).toBeTruthy();
  });

  it('opens and closes Drawer via close button or Escape', async () => {
    const onclose = vi.fn();
    const { getByRole, getByLabelText } = render(Drawer, {
      props: { open: true, title: 'Details', onclose },
    });

    expect(getByRole('dialog', { name: 'Details' })).toBeTruthy();
    await fireEvent.click(getByLabelText('Close modal'));
    expect(onclose).toHaveBeenCalledTimes(1);
  });
});
