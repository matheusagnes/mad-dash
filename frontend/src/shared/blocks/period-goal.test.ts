import { describe, expect, it } from 'vitest';
import { validateBlock } from './contract/validate';
import { blockToRows } from './blockToRows';
import type { GaugeBlock } from './types';

const goal = { field: 'paid_at', from: '2026-08-01', to: '2026-08-31', target: 250 };
const block: GaugeBlock = { type: 'gauge', value: 200, max: 250, min: 0, goal };

describe('period goal across reading channels', () => {
  it('preserves dates when validated for public and embedded dashboards and in data exports', () => {
    const validated = validateBlock({ ...block, max: 9999, min: -10 });
    expect(validated).toMatchObject(block);
    const rows = blockToRows(validated!);
    expect(rows?.headers).toEqual(['', '', 'from', 'to']);
    expect(rows?.rows).toEqual([['', '200 / 250', goal.from, goal.to]]);
  });
  it('never turns invalid goal metadata into a plausible unbounded gauge', () => {
    for (const patch of [
      { target: '250' },
      { target: 0 },
      { from: '2026-02-30' },
      { to: '2026-07-31' },
      { timezone: 'UTC' },
    ]) {
      expect(validateBlock({ ...block, goal: { ...goal, ...patch } })).toBeNull();
    }
  });
});
