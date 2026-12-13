import { describe, expect, it } from 'vitest';
import { evalConditionExpr, isFieldReadOnly, isFieldVisible } from './fieldConditions';

describe('isFieldVisible', () => {
  it('shows fields without conditional_field', () => {
    expect(isFieldVisible({}, {})).toBe(true);
  });

  it('checks truthiness when conditional_value is omitted', () => {
    expect(isFieldVisible({ conditional_field: 'has_note' }, { has_note: true })).toBe(true);
    expect(isFieldVisible({ conditional_field: 'has_note' }, { has_note: false })).toBe(false);
    expect(isFieldVisible({ conditional_field: 'has_note' }, {})).toBe(false);
  });

  it('matches single conditional_value and array conditional_value', () => {
    expect(
      isFieldVisible({ conditional_field: 'status', conditional_value: 'published' }, { status: 'published' })
    ).toBe(true);
    expect(
      isFieldVisible({ conditional_field: 'status', conditional_value: 'published' }, { status: 'draft' })
    ).toBe(false);
    expect(
      isFieldVisible(
        { conditional_field: 'status', conditional_value: ['approved', 'locked'] },
        { status: 'locked' }
      )
    ).toBe(true);
  });
});

describe('isFieldReadOnly', () => {
  it('respects static read_only flag', () => {
    expect(isFieldReadOnly({ read_only: true }, {})).toBe(true);
  });

  it('evaluates read_only_when expressions', () => {
    expect(isFieldReadOnly({ read_only_when: "status == 'locked'" }, { status: 'locked' })).toBe(true);
    expect(isFieldReadOnly({ read_only_when: "status == 'locked'" }, { status: 'draft' })).toBe(false);
    expect(
      isFieldReadOnly(
        { read_only_when: "kind == 'standard' && (status == 'locked' || !editable)" },
        { kind: 'standard', status: 'draft', editable: false }
      )
    ).toBe(true);
    expect(evalConditionExpr('invalid ==', {})).toBe(false);
  });
});
