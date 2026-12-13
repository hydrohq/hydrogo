// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { escapeHtml, sanitizeHtml } from './html';

describe('escapeHtml', () => {
  it('escapes the five markup characters', () => {
    expect(escapeHtml(`<b>"Tom" & 'Jerry'</b>`)).toBe('&lt;b&gt;&quot;Tom&quot; &amp; &#39;Jerry&#39;&lt;/b&gt;');
  });

  it('renders null and undefined as empty text', () => {
    expect(escapeHtml(null)).toBe('');
    expect(escapeHtml(undefined)).toBe('');
  });
});

describe('sanitizeHtml', () => {
  it('keeps allowlisted tags and text', () => {
    const fragment = sanitizeHtml('<p>Hello <strong>world</strong></p>');
    expect(fragment.textContent).toBe('Hello world');
    expect(fragment.querySelector('strong')).not.toBeNull();
  });

  it('drops script elements', () => {
    const fragment = sanitizeHtml('<p>safe</p><script>window.__xss = 1</script>');
    expect(fragment.querySelector('script')).toBeNull();
    expect(fragment.textContent).toBe('safe');
  });

  it('drops event handler attributes', () => {
    const fragment = sanitizeHtml('<p onerror="window.__xss = 1" onclick="alert(1)">text</p>');
    const p = fragment.querySelector('p');
    expect(p?.getAttribute('onerror')).toBeNull();
    expect(p?.getAttribute('onclick')).toBeNull();
    expect(p?.textContent).toBe('text');
  });

  it('drops javascript: links but keeps normal ones', () => {
    const fragment = sanitizeHtml('<a href="javascript:alert(1)">bad</a><a href="https://example.com">good</a>');
    const links = fragment.querySelectorAll('a');
    expect(links[0].getAttribute('href')).toBeNull();
    expect(links[1].getAttribute('href')).toBe('https://example.com');
  });

  it('drops iframes and inline styles', () => {
    const fragment = sanitizeHtml('<iframe src="https://evil.example"></iframe><div style="position:fixed">x</div>');
    expect(fragment.querySelector('iframe')).toBeNull();
    expect(fragment.querySelector('div')?.getAttribute('style')).toBeNull();
  });

  it('returns an empty fragment for empty input', () => {
    expect(sanitizeHtml('').childNodes.length).toBe(0);
  });
});
