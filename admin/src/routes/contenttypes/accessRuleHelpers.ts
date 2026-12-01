export type AccessRuleMode = 'default' | 'public' | 'authenticated' | 'owner' | 'admin' | 'custom';

export interface AccessRuleState {
  mode: AccessRuleMode;
  ownerField: string;
  customExpr: string;
}

const OWNER_FIELD_CANDIDATES = ['owner_id', 'author_id', 'user_id', 'member_id', 'created_by'];

export function pickDefaultOwnerField(fields: Array<{ id: string }>): string {
  for (const candidate of OWNER_FIELD_CANDIDATES) {
    if (fields.some((f) => f.id === candidate)) {
      return candidate;
    }
  }
  return fields.find((f) => f.id.trim() !== '')?.id || 'author_id';
}

const OWNER_LEFT_RE = /^(?:record\.)?([a-zA-Z_][a-zA-Z0-9_]*)\s*==\s*(?:@request\.auth\.id|@auth\.id)$/;
const OWNER_RIGHT_RE = /^(?:@request\.auth\.id|@auth\.id)\s*==\s*(?:record\.)?([a-zA-Z_][a-zA-Z0-9_]*)$/;

export function parseAccessRule(raw: string | undefined, fallbackOwnerField: string): AccessRuleState {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) {
    return { mode: 'default', ownerField: fallbackOwnerField, customExpr: '' };
  }
  const lower = trimmed.toLowerCase();
  if (lower === 'public' || lower === 'true') {
    return { mode: 'public', ownerField: fallbackOwnerField, customExpr: trimmed };
  }
  if (lower === 'member' || lower === 'authenticated') {
    return { mode: 'authenticated', ownerField: fallbackOwnerField, customExpr: trimmed };
  }
  if (lower === 'admin') {
    return { mode: 'admin', ownerField: fallbackOwnerField, customExpr: trimmed };
  }
  const leftMatch = OWNER_LEFT_RE.exec(trimmed);
  if (leftMatch) {
    return { mode: 'owner', ownerField: leftMatch[1], customExpr: trimmed };
  }
  const rightMatch = OWNER_RIGHT_RE.exec(trimmed);
  if (rightMatch) {
    return { mode: 'owner', ownerField: rightMatch[1], customExpr: trimmed };
  }
  return { mode: 'custom', ownerField: fallbackOwnerField, customExpr: trimmed };
}

export function serializeAccessRule(state: AccessRuleState): string {
  switch (state.mode) {
    case 'default':
      return '';
    case 'public':
      return 'public';
    case 'authenticated':
      return 'member';
    case 'owner':
      return state.ownerField.trim() ? `${state.ownerField.trim()} == @auth.id` : '';
    case 'admin':
      return 'admin';
    case 'custom':
      return state.customExpr.trim();
  }
}
