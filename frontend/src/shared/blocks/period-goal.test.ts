import { describe, expect, it } from 'vitest';
import { validateBlock } from './contract/validate';
import { blockToRows } from './blockToRows';
import { setBlockLocale } from './format';
import { goalLines } from './period-goal';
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

describe('how far along a goal is', () => {
  const pace = { state: 'behind', expected: 125, projection: 200 } as const;
  const lines = (block: GaugeBlock) => goalLines(block).map(({ text }) => text);

  it('says it in the language of the reader, with what the kind of goal means', () => {
    setBlockLocale('pt-BR');
    expect(lines({ ...block, pace })).toEqual([
      'Período da meta: 2026-08-01 a 2026-08-31',
      '200 de 250 · 80,0% da meta',
      'Abaixo do ritmo · esperado até hoje: 125 · neste ritmo: 200 no fim',
    ]);
    setBlockLocale('en');
    const limit = {
      ...block,
      goal: { ...goal, kind: 'limit' as const },
      pace: { state: 'exceeded' as const },
    };
    expect(lines(limit).slice(1)).toEqual(['200 of 250 · 80.0% of limit', 'Over the limit']);
    setBlockLocale('pt-BR');
  });

  it('keeps it when validated, and leaves out only what it does not know', () => {
    const kind = 'minimum' as const;
    expect(validateBlock({ ...block, goal: { ...goal, kind }, pace })).toMatchObject({
      goal: { kind },
      pace,
    });
    const unknown = validateBlock({ ...block, pace: { state: '<b>' } });
    expect(unknown).toMatchObject(block);
    expect(unknown).not.toHaveProperty('pace');
    expect(validateBlock({ ...block, goal: { ...goal, kind: 'other' } })).toBeNull();
  });
});
