// Single place for turning strings into markup in the admin app.
//
// Everything the admin renders goes through Svelte's `{value}` interpolation,
// which escapes on its own. These helpers exist for the rare case where markup
// has to be produced by hand (a print sheet, a clipboard/HTML export): the
// element and attribute list below is the allowlist, and anything outside it is
// dropped. `tools/htmlguard` keeps raw `{@html}`, `innerHTML` and
// `document.write` out of the app, so a future change has to come through here.

// Tags a hand-built document may use. Deliberately small: no embed, object,
// iframe, form or script.
const ALLOWED_TAGS = new Set([
  'a', 'b', 'blockquote', 'br', 'caption', 'code', 'dd', 'div', 'dl', 'dt',
  'em', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'hr', 'i', 'li', 'ol', 'p', 'pre',
  'small', 'span', 'strong', 'table', 'tbody', 'td', 'tfoot', 'th', 'thead',
  'tr', 'u', 'ul'
]);

// Attributes a hand-built document may keep. No on* handlers, no style, no
// srcdoc; href/src are checked separately below.
const ALLOWED_ATTRS = new Set(['class', 'colspan', 'href', 'rel', 'rowspan', 'target', 'title']);

const SAFE_URL = /^(?:https?:|mailto:|tel:|\/(?!\/)|#)/i;

// escapeHtml turns text into markup-safe text. Use it for values inside a
// hand-built string when building DOM nodes is not practical.
export function escapeHtml(value: unknown): string {
  return String(value ?? '').replace(/[&<>"']/g, (c) => {
    switch (c) {
      case '&': return '&amp;';
      case '<': return '&lt;';
      case '>': return '&gt;';
      case '"': return '&quot;';
      default: return '&#39;';
    }
  });
}

// sanitizeHtml parses markup and returns only allowlisted elements and
// attributes. It is the only supported way to turn a string of HTML into a DOM
// fragment; returns an empty fragment when the parser is unavailable.
export function sanitizeHtml(html: string): DocumentFragment {
  const fragment = document.createDocumentFragment();
  if (!html || typeof DOMParser === 'undefined') {
    return fragment;
  }
  const parsed = new DOMParser().parseFromString(`<body>${html}</body>`, 'text/html');
  copyAllowed(parsed.body, fragment.ownerDocument ?? document, fragment);
  return fragment;
}

function copyAllowed(from: Node, doc: Document, into: Node): void {
  from.childNodes.forEach((child) => {
    if (child.nodeType === 3) {
      into.appendChild(doc.createTextNode(child.nodeValue ?? ''));
      return;
    }
    if (child.nodeType !== 1) {
      return;
    }
    const el = child as Element;
    const tag = el.tagName.toLowerCase();
    if (!ALLOWED_TAGS.has(tag)) {
      return;
    }
    const clean = doc.createElement(tag);
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name.toLowerCase();
      if (!ALLOWED_ATTRS.has(name)) {
        continue;
      }
      if ((name === 'href' || name === 'target') && !isSafeAttr(name, attr.value)) {
        continue;
      }
      clean.setAttribute(name, attr.value);
    }
    copyAllowed(el, doc, clean);
    into.appendChild(clean);
  });
}

function isSafeAttr(name: string, value: string): boolean {
  const v = value.trim();
  if (name === 'target') {
    return v === '_blank' || v === '_self';
  }
  return SAFE_URL.test(v) && !v.toLowerCase().startsWith('javascript:');
}

// openPrintDocument opens a blank window and hands it to `build`, which fills
// the body with nodes (never a document.write of concatenated HTML). The
// browser print dialog follows, as the print/label sheets expect.
export function openPrintDocument(title: string, css: string, build: (doc: Document) => void): Window | null {
  const win = window.open('', '_blank', 'width=800,height=900');
  if (!win) {
    return null;
  }
  const doc = win.document;
  doc.open();
  // The fixed skeleton has no interpolated input; the guard checks every other sink.
  doc.write('<!doctype html><html><head><meta charset="utf-8"></head><body></body></html>'); // htmlguard:allow
  doc.close();
  doc.title = title;
  if (css) {
    const style = doc.createElement('style');
    style.textContent = css;
    doc.head.appendChild(style);
  }
  build(doc);
  setTimeout(() => {
    win.focus();
    win.print();
  }, 150);
  return win;
}
