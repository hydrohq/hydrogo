import type { ConfirmPrompt } from '$lib/api/types';
import type { ConfirmOptions } from '$lib/confirm';

export interface ConfirmDefaults {
  defaultEnabled: boolean;
  title: string;
  description?: string;
  confirmLabel: string;
  style?: string;
}

/**
 * Resolves an optional declarative YAML `confirm` block together with the
 * caller's defaults into `ConfirmOptions`, or `null` when confirmation is off.
 */
export function resolveConfirmPrompt(
  prompt: ConfirmPrompt | undefined,
  defaults: ConfirmDefaults
): ConfirmOptions | null {
  if (prompt && prompt.enabled === false) {
    return null;
  }
  if (!prompt && !defaults.defaultEnabled) {
    return null;
  }
  const effectiveStyle = prompt?.style || defaults.style;
  return {
    title: prompt?.title || defaults.title,
    description: prompt?.message || defaults.description,
    confirmLabel: prompt?.button || defaults.confirmLabel,
    variant: effectiveStyle === 'danger' ? 'destructive' : 'primary',
    ...(prompt?.require_text ? { requireText: prompt.require_text } : {}),
  };
}

/** Returns consistent semantic button classes for declarative actions, transitions, and conversions. */
export function actionButtonClasses(style?: string, base = 'h-8 px-3 rounded-md border text-xs font-medium transition-colors cursor-pointer disabled:opacity-50'): string {
  switch (style) {
    case 'danger':
      return `${base} border-destructive/40 bg-destructive/10 hover:bg-destructive/20 text-destructive`;
    case 'primary':
      return `${base} border-primary/30 bg-primary/10 hover:bg-primary/20 text-foreground`;
    default:
      return `${base} border-input bg-background hover:bg-accent text-foreground`;
  }
}
