import type { CollectionAction } from '$lib/api/types';

export interface ResolvedAction {
  label: string;
  href: string;
  isSvg: boolean;
}

export function resolveLinkActions(
  actions: CollectionAction[] | undefined,
  siteUrl: string | undefined,
  recordId: string | undefined,
  formData: Record<string, unknown>
): ResolvedAction[] {
  if (!actions?.length) return [];
  const base = (siteUrl || (typeof window !== 'undefined' ? window.location.origin : '')).replace(/\/+$/, '');
  return actions
    .map((act) => {
      let href = act.href || '';
      if (!href) return null;
      let missingToken = false;
      href = href.replace(/\{([a-zA-Z0-9_]+)\}/g, (_match, token: string) => {
        const rawVal = token === 'id' ? recordId : formData[token];
        const val = String(rawVal ?? '').trim();
        if (!val) {
          missingToken = true;
          return '';
        }
        return encodeURIComponent(val);
      });
      if (missingToken) return null;
      const fullHref = href.startsWith('/') ? `${base}${href}` : href;
      return { label: act.label, href: fullHref, isSvg: href.toLowerCase().endsWith('.svg') };
    })
    .filter((a): a is ResolvedAction => a !== null);
}
