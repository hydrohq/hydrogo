import { describe, expect, it } from 'vitest';
import {
  computeCanvasEdges,
  tidyWorkflowLayout,
  validateWorkflowGraph,
} from './workflowGraph';

describe('workflowGraph helpers', () => {
  it('validates missing action fields, targets, and DAG cycles cleanly', () => {
    const issues = validateWorkflowGraph({
      id: 'chase_leads',
      trigger: { event: 'content.updated', manual: true },
      steps: [
        { id: 's1', action: 'if_else', when: '', on_true: 's2', on_false: 'missing_target' },
        { id: 's2', action: 'mail.send', to: '', subject: '', next: 's1' },
      ],
    });
    const codes = issues.map((i) => i.code);
    expect(codes).toContain('required');
    expect(codes).toContain('unknown_target');
    expect(codes).toContain('cycle');
  });

  it('computes orthogonal Yes/No branch edges and deterministic tidy layout', () => {
    const laid = tidyWorkflowLayout([
      { id: 'branch', action: 'if_else', when: 'event.amount >= 500', on_true: 'yes_step', on_false: 'no_step' },
      { id: 'no_step', action: 'mail.send', to: 'a@b.com', subject: 'No' },
      { id: 'yes_step', action: 'record.create', collection: 'tasks' },
    ]);
    expect(laid[0].ui?.x).toBeLessThan(laid[1].ui?.x ?? 0);
    expect(laid[1].ui?.y).not.toBe(laid[2].ui?.y);

    const edges = computeCanvasEdges(laid);
    expect(edges.some((e) => e.fromType === 'trigger')).toBe(true);
    expect(edges.some((e) => e.edgeKind === 'on_true' && e.label === 'Yes')).toBe(true);
    expect(edges.some((e) => e.edgeKind === 'on_false' && e.label === 'No')).toBe(true);
  });
});
