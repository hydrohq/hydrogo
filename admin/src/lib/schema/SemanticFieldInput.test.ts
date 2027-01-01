// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import SemanticFieldInput from './SemanticFieldInput.svelte';

describe('SemanticFieldInput', () => {
  it('renders rating, currency, email, and url semantic formats', async () => {
    const onchange = vi.fn();
    for (const field of [
      { id: 'rating', label: 'Rating', kind: 'number', format: 'rating' },
      { id: 'price', label: 'Price', kind: 'number', format: 'currency', currency: 'USD' },
      { id: 'email', label: 'Email', kind: 'text', format: 'email' },
      { id: 'site', label: 'Website', kind: 'text', format: 'url' },
    ]) {
      const r = render(SemanticFieldInput, {
        props: {
          id: `f-${field.id}`,
          field: field as never,
          formData: {},
          value: field.format === 'rating' ? 3 : field.format === 'url' ? 'https://hydrogo.dev' : field.format === 'email' ? 'a@b.com' : 42,
          onchange,
        },
      });
      expect(screen.getByText(field.label)).toBeTruthy();
      const buttons = r.container.querySelectorAll('button');
      if (buttons[0]) await fireEvent.click(buttons[0]);
      r.unmount();
    }
  });
});
