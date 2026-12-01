// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
import RichTextEditor from './RichTextEditor.svelte';
import NewsEditorView from '../../../routes/news/NewsEditorView.svelte';
import { api } from '$lib/api/client';
import { router } from '$lib/router.svelte';

describe('RichTextEditor', () => {
  it('mounts a real TipTap editor with the toolbar and an empty word count', async () => {
    render(RichTextEditor, { props: { value: '' } });

    await waitFor(() => expect(screen.getByLabelText('Undo')).toBeTruthy());
    expect(screen.getByText('0 words')).toBeTruthy();
    expect(document.querySelector('.tiptap')).toBeTruthy();
  });

  it('loads plain text and Quill Delta content without mutating the bound value on mount', async () => {
    let current = 'Plain text body';
    render(RichTextEditor, {
      props: {
        get value() {
          return current;
        },
        set value(next: string) {
          current = next;
        },
      },
    });

    await waitFor(() => expect(document.querySelector('.tiptap')?.textContent).toContain('Plain text body'));
    expect(current).toBe('Plain text body');

    let deltaCurrent = JSON.stringify({ ops: [{ insert: 'Delta paragraph\n' }] });
    render(RichTextEditor, {
      props: {
        get value() {
          return deltaCurrent;
        },
        set value(next: string) {
          deltaCurrent = next;
        },
      },
    });

    await waitFor(() => expect(document.querySelectorAll('.tiptap')[1]?.textContent).toContain('Delta paragraph'));
    expect(deltaCurrent).toBe(JSON.stringify({ ops: [{ insert: 'Delta paragraph\n' }] }));
  });

  it('keeps NewsEditorView clean when opening an untouched plain-text news article', async () => {
    router.setDirty(false);
    const spy = vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        id: 'nw_073',
        title: 'Release Notes',
        slug: 'release-notes',
        body: 'Plain text article body without HTML tags.',
        status: 'published',
        tags: ['release'],
        version: 1,
      },
    });

    render(NewsEditorView, { props: { id: 'nw_073' } });

    await waitFor(() => expect(document.querySelector('.tiptap')?.textContent).toContain('Plain text article body'));
    await new Promise((r) => setTimeout(r, 20));
    expect(router.isDirty).toBe(false);
    spy.mockRestore();
  });

  it('shows the label and the error message when given', async () => {
    render(RichTextEditor, { props: { value: '', label: 'Body', error: 'Body is required' } });

    expect(screen.getByText('Body')).toBeTruthy();
    expect(screen.getByText('Body is required')).toBeTruthy();
  });
});
