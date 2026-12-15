import { beforeEach, describe, expect, it } from 'vitest';
import { auth } from './auth.svelte';

describe('auth.hasPermission', () => {
  beforeEach(() => {
    auth.user = null;
    auth.permissions = [];
  });

  it('works safely when passed unbound as a callback', () => {
    const check = auth.hasPermission;
    expect(check('admin.content.write')).toBe(false);

    auth.user = { id: 'u1', email: 'editor@example.com', role: 'editor', active: true };
    auth.permissions = ['admin.content.read'];
    expect(check('admin.content.read')).toBe(true);
    expect(check('admin.content.write')).toBe(false);

    auth.user = { id: 'u2', email: 'admin@example.com', role: 'admin', active: true };
    expect(check('admin.content.write')).toBe(true);
  });
});
