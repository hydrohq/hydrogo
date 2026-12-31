// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { portal } from './portal';

describe('portal action', () => {
  it('mounts the node directly under document.body and removes it on destroy', () => {
    const parent = document.createElement('div');
    const node = document.createElement('div');
    parent.appendChild(node);
    document.body.appendChild(parent);

    const handle = portal(node);
    expect(node.parentElement).toBe(document.body);
    expect(parent.children.length).toBe(0);

    handle.destroy?.();
    expect(node.parentElement).toBeNull();
    parent.remove();
  });

  it('re-targets when update receives a new container element', () => {
    const first = document.createElement('div');
    const second = document.createElement('div');
    const node = document.createElement('span');
    document.body.append(first, second);

    const handle = portal(node, first);
    expect(node.parentElement).toBe(first);

    handle.update?.(second);
    expect(node.parentElement).toBe(second);

    handle.destroy?.();
    expect(node.parentElement).toBeNull();
    first.remove();
    second.remove();
  });
});
