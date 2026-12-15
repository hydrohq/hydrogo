export interface RecordNavInfo {
  index: number;
  total: number;
  prevId: string | null;
  nextId: string | null;
}

const PREFIX = 'hydro_rec_nav:';
const memoryLists = new Map<string, string[]>();

function readList(type: string): string[] {
  const mem = memoryLists.get(type);
  if (mem) return mem;
  try {
    const raw = typeof sessionStorage !== 'undefined' ? sessionStorage.getItem(PREFIX + type) : null;
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      const list = parsed.map((v) => String(v)).filter(Boolean);
      memoryLists.set(type, list);
      return list;
    }
  } catch {
    // Ignore storage errors in SSR / hardened privacy contexts.
  }
  return [];
}

/** Saves the latest ordered record IDs seen while browsing a collection list. */
export function setRecordList(type: string, ids: string[]): void {
  if (!type) return;
  const clean = ids.map((v) => String(v)).filter(Boolean);
  memoryLists.set(type, clean);
  try {
    if (typeof sessionStorage !== 'undefined') {
      sessionStorage.setItem(PREFIX + type, JSON.stringify(clean));
    }
  } catch {
    // Ignore storage quota or private mode failures.
  }
}

/** Returns sibling Prev/Next IDs and 1-based position when the current ID is in the list. */
export function getRecordNav(type: string, currentId: string | undefined): RecordNavInfo | null {
  if (!type || !currentId) return null;
  const ids = readList(type);
  if (ids.length <= 1) return null;
  const pos = ids.indexOf(String(currentId));
  if (pos === -1) return null;
  return {
    index: pos + 1,
    total: ids.length,
    prevId: pos > 0 ? ids[pos - 1] : null,
    nextId: pos < ids.length - 1 ? ids[pos + 1] : null,
  };
}

export function clearRecordNav(type?: string): void {
  if (type) {
    memoryLists.delete(type);
    try {
      if (typeof sessionStorage !== 'undefined') sessionStorage.removeItem(PREFIX + type);
    } catch {}
    return;
  }
  memoryLists.clear();
  try {
    if (typeof sessionStorage !== 'undefined') {
      for (const k of Object.keys(sessionStorage)) {
        if (k.startsWith(PREFIX)) sessionStorage.removeItem(k);
      }
    }
  } catch {}
}
