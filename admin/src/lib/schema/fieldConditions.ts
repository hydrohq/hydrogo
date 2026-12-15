import type { Field } from '$lib/api/types';

/**
 * Evaluates whether a field should be visible based on its declarative
 * `conditional_field` and `conditional_value` metadata.
 */
export function isFieldVisible(
  field: Partial<Pick<Field, 'conditional_field' | 'conditional_value'>>,
  values: Record<string, unknown>
): boolean {
  if (!field.conditional_field) return true;
  const actual = values[field.conditional_field];
  if (field.conditional_value === undefined || field.conditional_value === null) {
    return Boolean(actual);
  }
  if (Array.isArray(field.conditional_value)) {
    return field.conditional_value.some((v) => String(v) === String(actual ?? ''));
  }
  return String(actual ?? '') === String(field.conditional_value);
}

/**
 * Evaluates whether a field is read-only based on `read_only` (which the server
 * also sets to true when the user lacks `write_permission`) or `read_only_when`.
 */
export function isFieldReadOnly(
  field: Partial<Pick<Field, 'read_only' | 'read_only_when'>>,
  values: Record<string, unknown>
): boolean {
  if (field.read_only) return true;
  if (!field.read_only_when) return false;
  return evalConditionExpr(field.read_only_when, values);
}

/**
 * Lightweight, side-effect-free evaluator for `read_only_when` expressions
 * (`a == 'x'`, `a != 'y'`, `!flag`, `a == true`, `&&`, `||`).
 * Fails closed to `false` (editable); the server also enforces read_only_when on write.
 */
export function evalConditionExpr(expr: string, values: Record<string, unknown>): boolean {
  return evalConditionExprOrNull(expr, values) ?? false;
}

/**
 * Evaluates a `when` condition for a declarative record action. An action whose
 * condition cannot be evaluated yet stays visible (the server still enforces
 * it); only a condition that clearly evaluates to false hides the button.
 */
export function isActionAvailable(
  action: Pick<{ when?: string }, 'when'>,
  values: Record<string, unknown>
): boolean {
  const when = (action.when ?? '').trim();
  if (!when) return true;
  const result = evalConditionExprOrNull(when, values);
  return result === null ? true : result;
}

function evalConditionExprOrNull(expr: string, values: Record<string, unknown>): boolean | null {
  const trimmed = expr.trim();
  if (!trimmed) return null;

  const orParts = splitTopLevel(trimmed, '||');
  if (orParts.length > 1) {
    const results = orParts.map((part) => evalConditionExprOrNull(part, values));
    if (results.some((result) => result === true)) return true;
    if (results.some((result) => result === null)) return null;
    return false;
  }

  const andParts = splitTopLevel(trimmed, '&&');
  if (andParts.length > 1) {
    const results = andParts.map((part) => evalConditionExprOrNull(part, values));
    if (results.some((result) => result === false)) return false;
    if (results.some((result) => result === null)) return null;
    return true;
  }

  if (trimmed.startsWith('(') && trimmed.endsWith(')')) {
    return evalConditionExprOrNull(trimmed.slice(1, -1), values);
  }

  if (trimmed.startsWith('!')) {
    const inner = evalConditionExprOrNull(trimmed.slice(1), values);
    return inner === null ? null : !inner;
  }

  const emptyMatch = trimmed.match(/^empty\(([a-zA-Z_][a-zA-Z0-9_]*)\)$/);
  if (emptyMatch) {
    const value = values[emptyMatch[1]];
    return value === undefined || value === null || value === '';
  }

  const cmpMatch = trimmed.match(/^([a-zA-Z_][a-zA-Z0-9_]*)\s*(==|!=|>=|<=|>|<)\s*(.+)$/);
  if (cmpMatch) {
    const [, fieldName, op, rawLiteral] = cmpMatch;
    const left = values[fieldName];
    const right = parseLiteral(rawLiteral.trim());
    if (op === '==' || op === '!=') {
      const equal =
        right === ''
          ? left === undefined || left === null || left === ''
          : typeof right === 'boolean'
            ? Boolean(left) === right
            : String(left ?? '') === String(right);
      return op === '==' ? equal : !equal;
    }
    if (typeof right !== 'number' && typeof right !== 'string') return null;
    const leftNumber = typeof left === 'number' ? left : Number(left);
    const rightNumber = typeof right === 'number' ? right : Number(right);
    const bothNumeric =
      left !== '' && left !== null && left !== undefined && !Number.isNaN(leftNumber) && !Number.isNaN(rightNumber);
    const l = bothNumeric ? leftNumber : String(left ?? '');
    const r = bothNumeric ? rightNumber : String(right);
    if (!bothNumeric && (typeof l !== 'string' || typeof r !== 'string' || l === '')) return null;
    if (op === '>') return l > r;
    if (op === '>=') return l >= r;
    if (op === '<') return l < r;
    return l <= r;
  }

  if (/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(trimmed)) {
    return Boolean(values[trimmed]);
  }

  return null;
}

function splitTopLevel(expr: string, op: '&&' | '||'): string[] {
  const parts: string[] = [];
  let depth = 0;
  let inSingle = false;
  let inDouble = false;
  let start = 0;

  for (let i = 0; i < expr.length; i++) {
    const ch = expr[i];
    if (ch === "'" && !inDouble) inSingle = !inSingle;
    else if (ch === '"' && !inSingle) inDouble = !inDouble;
    else if (!inSingle && !inDouble) {
      if (ch === '(') depth++;
      else if (ch === ')') depth = Math.max(0, depth - 1);
      else if (depth === 0 && expr.slice(i, i + op.length) === op) {
        parts.push(expr.slice(start, i).trim());
        start = i + op.length;
        i += op.length - 1;
      }
    }
  }
  parts.push(expr.slice(start).trim());
  return parts;
}

function parseLiteral(raw: string): string | boolean | number {
  if ((raw.startsWith("'") && raw.endsWith("'")) || (raw.startsWith('"') && raw.endsWith('"'))) {
    return raw.slice(1, -1);
  }
  if (raw === 'true') return true;
  if (raw === 'false') return false;
  if (/^-?\d+(\.\d+)?$/.test(raw)) return Number(raw);
  return raw;
}
