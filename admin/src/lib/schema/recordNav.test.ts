// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { clearRecordNav, getRecordNav, setRecordList } from './recordNav';

describe('recordNav', () => {
  beforeEach(() => {
    clearRecordNav();
  });

  it('tracks ordered siblings and returns prev/next IDs cleanly', () => {
    setRecordList('invoices', ['inv_1', 'inv_2', 'inv_3']);

    expect(getRecordNav('invoices', 'inv_1')).toEqual({
      index: 1,
      total: 3,
      prevId: null,
      nextId: 'inv_2',
    });
    expect(getRecordNav('invoices', 'inv_2')).toEqual({
      index: 2,
      total: 3,
      prevId: 'inv_1',
      nextId: 'inv_3',
    });
    expect(getRecordNav('invoices', 'inv_3')).toEqual({
      index: 3,
      total: 3,
      prevId: 'inv_2',
      nextId: null,
    });
  });

  it('returns null when list has <= 1 item or ID is unknown', () => {
    setRecordList('invoices', ['only_one']);
    expect(getRecordNav('invoices', 'only_one')).toBeNull();

    setRecordList('invoices', ['a', 'b']);
    expect(getRecordNav('invoices', 'missing')).toBeNull();
    expect(getRecordNav('other', 'a')).toBeNull();
  });
});
