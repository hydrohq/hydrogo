const STORAGE_PREFIX = 'hydro_col_widths:';
const MIN_WIDTH = 90;
const MAX_WIDTH = 560;

export function loadColumnWidths(collectionId: string): Record<string, number> {
  if (typeof window === 'undefined' || !collectionId) return {};
  try {
    const raw = window.localStorage.getItem(`${STORAGE_PREFIX}${collectionId}`);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object') return {};
    const out: Record<string, number> = {};
    for (const [k, v] of Object.entries(parsed)) {
      if (typeof v === 'number' && Number.isFinite(v)) {
        out[k] = clampColumnWidth(v);
      }
    }
    return out;
  } catch {
    return {};
  }
}

export function saveColumnWidths(collectionId: string, widths: Record<string, number>): void {
  if (typeof window === 'undefined' || !collectionId) return;
  try {
    if (Object.keys(widths).length === 0) {
      window.localStorage.removeItem(`${STORAGE_PREFIX}${collectionId}`);
    } else {
      window.localStorage.setItem(`${STORAGE_PREFIX}${collectionId}`, JSON.stringify(widths));
    }
  } catch {
    // Storage quota or privacy mode; ignore silently.
  }
}

export function clampColumnWidth(width: number): number {
  return Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, Math.round(width)));
}
